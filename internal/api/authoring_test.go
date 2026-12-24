package api

import (
	"net/http"
	"strings"
	"testing"
)

func TestValidateScenarioAcceptsGoodScenario(t *testing.T) {
	srv, _, _ := newServer(t)
	body := map[string]any{
		"apiVersion":      "haytham.dev/v1",
		"slug":            "editor-demo",
		"name":            "Editor demo",
		"difficulty":      "beginner",
		"category":        "ctf",
		"durationMinutes": 60,
		"objectives":      []map[string]any{{"id": "sqli", "description": "SQL injection", "points": 100}},
		"hosts":           []map[string]any{{"name": "web", "image": "nginx", "ports": []map[string]any{{"name": "http", "port": 80}}}},
	}
	rec, out := do(t, srv, http.MethodPost, "/v1/scenarios/validate", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("validate = %d %v", rec.Code, out)
	}
	if out["valid"] != true {
		t.Fatalf("expected valid, got %v", out)
	}
	y, _ := out["yaml"].(string)
	if !strings.Contains(y, "slug: editor-demo") || out["slug"] != "editor-demo" {
		t.Fatalf("canonical yaml missing: %v", out)
	}
}

func TestValidateScenarioReportsErrors(t *testing.T) {
	srv, _, _ := newServer(t)
	// Missing objectives and hosts: invalid, but reported as a 200 with valid:false.
	body := map[string]any{
		"apiVersion": "haytham.dev/v1", "slug": "bad", "name": "Bad",
		"difficulty": "beginner", "category": "ctf", "durationMinutes": 60,
	}
	rec, out := do(t, srv, http.MethodPost, "/v1/scenarios/validate", body)
	if rec.Code != http.StatusOK || out["valid"] != false {
		t.Fatalf("expected 200 valid:false, got %d %v", rec.Code, out)
	}
	if _, ok := out["error"].(string); !ok {
		t.Fatalf("expected an error message, got %v", out)
	}
}
