package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/scoring"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

func digest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func scoringServer(t *testing.T) (http.Handler, string) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	sc.Objectives = []scenario.Objective{{ID: "sqli", Description: "SQLi", Points: 100}}
	sc.Flags = []scenario.Flag{{ID: "f-sqli", Objective: "sqli", SHA256: digest("FLAG{win}")}}
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	sink := telemetry.NewMemorySink(0)
	srv := New(log, m, st, Options{
		Telemetry: &Telemetry{Sink: sink, Querier: sink},
		Scoring: &Scoring{
			Engine: scoring.Default(), Store: st, Events: sink,
			Detections: scoring.NoDetections{}, Components: scoring.NopComponentWriter{}, Sink: sink,
		},
	})
	team := newTeam(t, st)
	_, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	m.Wait()
	return srv, body["id"].(string)
}

func TestScoreStartsAtZero(t *testing.T) {
	srv, run := scoringServer(t)
	rec, body := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/score", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("score = %d %v", rec.Code, body)
	}
	if body["score"].(float64) != 0 {
		t.Fatalf("initial score = %v, want 0", body["score"])
	}
	objs := body["objectives"].([]any)
	if len(objs) != 1 || objs[0].(map[string]any)["completed"] != false {
		t.Fatalf("objectives = %v", objs)
	}
}

func TestSubmitFlagScores(t *testing.T) {
	srv, run := scoringServer(t)

	rec, body := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/flags", map[string]any{"flag": "FLAG{win}"})
	if rec.Code != http.StatusOK || body["captured"] != true || body["objective"] != "sqli" {
		t.Fatalf("submit = %d %v", rec.Code, body)
	}
	// Objective (100) plus a speed bonus for an immediate capture.
	if body["score"].(float64) < 100 {
		t.Fatalf("score after capture = %v, want >= 100", body["score"])
	}

	// The objective now reads completed.
	_, s := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/score", nil)
	if s["objectives"].([]any)[0].(map[string]any)["completed"] != true {
		t.Fatalf("objective not marked completed: %v", s["objectives"])
	}

	// Re-submitting the same flag is idempotent.
	_, again := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/flags", map[string]any{"flag": "FLAG{win}"})
	if again["already"] != true {
		t.Fatalf("resubmit should report already: %v", again)
	}
}

func TestWrongFlagNoCapture(t *testing.T) {
	srv, run := scoringServer(t)
	rec, body := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/flags", map[string]any{"flag": "nope"})
	if rec.Code != http.StatusOK || body["captured"] != false {
		t.Fatalf("wrong flag = %d %v", rec.Code, body)
	}
}
