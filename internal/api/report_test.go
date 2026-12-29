package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/scoring"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

func reportServer(t *testing.T) (http.Handler, *telemetry.MemorySink, string) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	sc.MitreTechniques = []string{"T1082"}
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	cat, err := atomics.Load()
	if err != nil {
		t.Fatal(err)
	}
	sink := telemetry.NewMemorySink(0)
	srv := New(log, m, st, Options{
		Scoring: &Scoring{
			Engine: scoring.Default(), Store: st, Events: sink,
			Detections: scoring.NoDetections{}, Components: scoring.NopComponentWriter{}, Sink: sink,
		},
		Coverage:  &Coverage{Events: sink, Catalogue: cat},
		Telemetry: &Telemetry{Querier: sink, Sink: sink},
	})
	team := newTeam(t, st)
	_, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	m.Wait()
	return srv, sink, body["id"].(string)
}

func TestAfterActionReportAggregates(t *testing.T) {
	srv, sink, run := reportServer(t)
	runID := uuid.MustParse(run)

	// Some range activity: one attacker atomic executing a planned technique.
	if err := sink.Emit(context.Background(), telemetry.AtomicEvent(runID, "attacker", "t1082", "T1082", true, true, false, 0)); err != nil {
		t.Fatal(err)
	}

	rec, body := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/report", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("report = %d %v", rec.Code, body)
	}

	runSec, _ := body["run"].(map[string]any)
	if runSec["scenario"] == nil || runSec["status"] == nil {
		t.Fatalf("run summary missing: %v", runSec)
	}
	if body["score"] == nil {
		t.Fatal("score section missing")
	}
	cov, _ := body["coverage"].(map[string]any)
	if cov == nil || cov["planned"].(float64) != 1 || cov["executed"].(float64) != 1 {
		t.Fatalf("coverage section wrong: %v", body["coverage"])
	}
	ev, _ := body["events"].(map[string]any)
	if ev == nil || ev["total"].(float64) < 1 || ev["attacker"].(float64) < 1 {
		t.Fatalf("events summary wrong: %v", body["events"])
	}
}

func TestAfterActionReportInstructorOnly(t *testing.T) {
	// With auth on, a trainee cannot read the report (the instructor gate rejects it before aggregation).
	e := newAuthEnv(t)
	team := e.must(http.StatusCreated, "instructor", http.MethodPost, "/v1/teams", map[string]any{"name": "red"})
	created := e.must(http.StatusAccepted, "instructor", http.MethodPost, "/v1/runs",
		map[string]any{"scenario": e.slug, "team_id": team["id"]})
	e.m.Wait()
	run := created["id"].(string)
	e.must(http.StatusForbidden, "alice", http.MethodGet, "/v1/runs/"+run+"/report", nil)
	e.must(http.StatusOK, "instructor", http.MethodGet, "/v1/runs/"+run+"/report", nil)
}

func TestAfterActionReportMarkdown(t *testing.T) {
	srv, sink, run := reportServer(t)
	runID := uuid.MustParse(run)
	if err := sink.Emit(context.Background(), telemetry.AtomicEvent(runID, "attacker", "t1082", "T1082", true, true, false, 0)); err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/runs/"+run+"/report?format=md", nil)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("md report = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/markdown") {
		t.Fatalf("content-type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, ".md") {
		t.Fatalf("content-disposition = %q", cd)
	}
	body := rec.Body.String()
	for _, want := range []string{"# After-action report", "## Score", "## ATT&CK coverage", "## Activity"} {
		if !strings.Contains(body, want) {
			t.Fatalf("markdown missing %q:\n%s", want, body)
		}
	}
}
