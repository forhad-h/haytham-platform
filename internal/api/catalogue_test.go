package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

func catalogueServer(t *testing.T, sc scenario.Scenario) http.Handler {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return New(log, m, st)
}

func TestGetScenarioHasVersionAndYAML(t *testing.T) {
	sc := storetest.Scenario()
	srv := catalogueServer(t, sc)

	rec, body := do(t, srv, http.MethodGet, "/v1/scenarios/"+sc.Slug, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get scenario = %d %v", rec.Code, body)
	}
	version, _ := body["version"].(string)
	if len(version) != 12 {
		t.Fatalf("version = %q, want a 12-char digest", version)
	}
	y, _ := body["yaml"].(string)
	if !strings.Contains(y, "slug: "+sc.Slug) {
		t.Fatalf("yaml missing slug: %q", y)
	}

	// The list view carries the same version.
	_, list := do(t, srv, http.MethodGet, "/v1/scenarios", nil)
	got := list["scenarios"].([]any)[0].(map[string]any)["version"]
	if got != version {
		t.Fatalf("list version %v != detail version %v", got, version)
	}
}

func TestGetScenarioNotFound(t *testing.T) {
	srv := catalogueServer(t, storetest.Scenario())
	rec, _ := do(t, srv, http.MethodGet, "/v1/scenarios/nope", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("unknown scenario = %d, want 404", rec.Code)
	}
}

func TestExportScenarioYAML(t *testing.T) {
	sc := storetest.Scenario()
	srv := catalogueServer(t, sc)
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/scenarios/"+sc.Slug+"/export", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("export = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/yaml" {
		t.Fatalf("content-type = %q", ct)
	}
	if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, sc.Slug+".yaml") {
		t.Fatalf("content-disposition = %q", cd)
	}
	if !strings.Contains(rec.Body.String(), "slug: "+sc.Slug) {
		t.Fatalf("export body missing slug:\n%s", rec.Body.String())
	}
}

func TestVersionChangesWithContent(t *testing.T) {
	a := storetest.Scenario()
	b := storetest.Scenario()
	b.Slug = a.Slug // same slug, different content
	b.Name = "Different name entirely"
	_, va := canonicalVersion(t, a)
	_, vb := canonicalVersion(t, b)
	if va == vb {
		t.Fatalf("version did not change with content: %s", va)
	}
}

func canonicalVersion(t *testing.T, sc scenario.Scenario) (string, string) {
	t.Helper()
	return canonicalScenario(sc)
}
