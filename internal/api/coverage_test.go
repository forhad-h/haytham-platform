package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

func coverageServer(t *testing.T) (http.Handler, *telemetry.MemorySink, string) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	sc.MitreTechniques = []string{"T1059.004", "T1082"}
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
	srv := New(log, m, st, Options{Coverage: &Coverage{Events: sink, Catalogue: cat}})
	team := newTeam(t, st)
	_, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	m.Wait()
	return srv, sink, body["id"].(string)
}

func TestCoveragePlannedThenExecuted(t *testing.T) {
	srv, sink, run := coverageServer(t)
	runID := uuid.MustParse(run)

	// Before any execution, scenario techniques read as planned, not executed.
	rec, body := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/coverage", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("coverage = %d %v", rec.Code, body)
	}
	if body["planned"].(float64) != 2 || body["executed"].(float64) != 0 {
		t.Fatalf("summary = %v, want planned 2 executed 0", body)
	}

	// Record an atomic run of T1082; coverage then marks it executed.
	if err := sink.Emit(context.Background(), telemetry.AtomicEvent(runID, "dvwa", "t1082", "T1082", false, true, false, 0)); err != nil {
		t.Fatal(err)
	}
	_, body = do(t, srv, http.MethodGet, "/v1/runs/"+run+"/coverage", nil)
	if body["executed"].(float64) != 1 {
		t.Fatalf("executed = %v, want 1", body["executed"])
	}
	found := false
	for _, tq := range body["techniques"].([]any) {
		m := tq.(map[string]any)
		if m["id"] == "T1082" && m["executed"] == true {
			found = true
		}
	}
	if !found {
		t.Fatalf("T1082 not executed in %v", body["techniques"])
	}
}

func TestCoverageNavigatorLayer(t *testing.T) {
	srv, _, run := coverageServer(t)
	rec, body := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/coverage/navigator", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("navigator = %d", rec.Code)
	}
	if body["domain"] != "enterprise-attack" {
		t.Fatalf("navigator domain = %v", body["domain"])
	}
	if techs, _ := body["techniques"].([]any); len(techs) != 2 {
		t.Fatalf("navigator techniques = %d, want 2", len(techs))
	}
}

func TestCoverageOffWhenUnconfigured(t *testing.T) {
	srv, _, slug := newServer(t)
	_, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": slug, "team_id": teamA})
	run := body["id"].(string)
	rec, _ := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/coverage", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("coverage should be absent without the option, got %d", rec.Code)
	}
}
