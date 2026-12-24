package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/policy"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

func policyServer(t *testing.T, allow ...string) (http.Handler, store.Store, scenario.Scenario) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario() // image "nginx" → docker.io/library/nginx, unpinned
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return New(log, m, st, Options{ImagePolicy: policy.ImagePolicy{Allow: allow}}), st, sc
}

func TestRunCreationRejectsImageOffAllowList(t *testing.T) {
	srv, st, sc := policyServer(t, "ghcr.io/forhad-h/")
	team := newTeam(t, st)
	rec, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("create run = %d %v, want 422", rec.Code, body)
	}
	findings, _ := body["policy"].([]any)
	if len(findings) == 0 {
		t.Fatalf("expected policy findings in the response: %v", body)
	}
}

func TestRunCreationAllowsImageOnAllowList(t *testing.T) {
	srv, st, sc := policyServer(t, "docker.io/library/")
	team := newTeam(t, st)
	rec, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create run = %d %v, want 202", rec.Code, body)
	}
}

func TestValidateReportsPolicyWarnings(t *testing.T) {
	srv, _, _ := policyServer(t) // no allow-list → unpinned image is a warning, not a denial
	rec, body := do(t, srv, http.MethodPost, "/v1/scenarios/validate", map[string]any{
		"apiVersion": "haytham.dev/v1", "slug": "pin-smoke", "name": "Pin smoke",
		"difficulty": "beginner", "category": "ctf", "durationMinutes": 60,
		"objectives": []map[string]any{{"id": "o1", "description": "d", "points": 10}},
		"hosts":      []map[string]any{{"name": "web", "image": "nginx", "ports": []map[string]any{{"name": "http", "port": 80}}}},
	})
	if rec.Code != http.StatusOK || body["valid"] != true {
		t.Fatalf("validate = %d %v", rec.Code, body)
	}
	findings, _ := body["policy"].([]any)
	if len(findings) != 1 {
		t.Fatalf("expected one pinning warning, got %v", body["policy"])
	}
	f := findings[0].(map[string]any)
	if f["rule"] != "image-pinned" || f["severity"] != "warn" {
		t.Fatalf("wrong finding: %v", f)
	}
}
