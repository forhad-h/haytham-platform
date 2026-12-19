package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

type readyRanges struct{}

func (readyRanges) Provision(_ context.Context, t rangeprov.Target, _ scenario.Scenario) (string, error) {
	return rangeprov.NamespaceFor(t.RunID), nil
}
func (readyRanges) WaitReady(context.Context, string, scenario.Scenario) error { return nil }
func (readyRanges) Teardown(context.Context, string) error                     { return nil }

func newServer(t *testing.T) (*Server, *orchestrator.Manager, string) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	srv := New(log, m, st)
	teamA, teamB = newTeam(t, st), newTeam(t, st)
	return srv, m, sc.Slug
}

// teamA and teamB are teams that exist in the store of the latest newServer.
var teamA, teamB string

func newTeam(t *testing.T, st store.Identity) string {
	t.Helper()
	team, err := st.CreateTeam(context.Background(), "team-"+uuid.NewString()[:8])
	if err != nil {
		t.Fatal(err)
	}
	return team.ID.String()
}

func do(t *testing.T, h http.Handler, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, path, &buf))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestHealth(t *testing.T) {
	srv, _, _ := newServer(t)
	rec, body := do(t, srv, http.MethodGet, "/healthz", nil)
	if rec.Code != http.StatusOK || body["status"] != "ok" {
		t.Fatalf("health = %d %v", rec.Code, body)
	}
}

func TestScenarios(t *testing.T) {
	srv, _, slug := newServer(t)
	rec, body := do(t, srv, http.MethodGet, "/v1/scenarios", nil)
	list, _ := body["scenarios"].([]any)
	if rec.Code != http.StatusOK || len(list) != 1 || list[0].(map[string]any)["slug"] != slug {
		t.Fatalf("scenarios = %d %v", rec.Code, body)
	}
}

func TestRunLifecycle(t *testing.T) {
	srv, m, slug := newServer(t)

	rec, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": slug, "team_id": teamA})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("create = %d %v", rec.Code, body)
	}
	id, _ := body["id"].(string)
	if rec.Header().Get("Location") != "/v1/runs/"+id || body["status"] != "pending" {
		t.Fatalf("create body = %v", body)
	}
	m.Wait()

	rec, body = do(t, srv, http.MethodGet, "/v1/runs/"+id, nil)
	if rec.Code != http.StatusOK || body["status"] != "running" {
		t.Fatalf("get = %d %v", rec.Code, body)
	}
	rec, body = do(t, srv, http.MethodGet, "/v1/runs", nil)
	if runs, _ := body["runs"].([]any); rec.Code != http.StatusOK || len(runs) != 1 {
		t.Fatalf("list = %d %v", rec.Code, body)
	}

	rec, _ = do(t, srv, http.MethodDelete, "/v1/runs/"+id, nil)
	if rec.Code != http.StatusAccepted {
		t.Fatalf("delete = %d", rec.Code)
	}
	m.Wait()
	_, body = do(t, srv, http.MethodGet, "/v1/runs/"+id, nil)
	if body["status"] != "completed" {
		t.Fatalf("after delete = %v", body)
	}
	if rec, _ = do(t, srv, http.MethodDelete, "/v1/runs/"+id, nil); rec.Code != http.StatusConflict {
		t.Fatalf("second delete = %d", rec.Code)
	}
}

func TestRunErrors(t *testing.T) {
	srv, _, slug := newServer(t)
	cases := []struct {
		method, path string
		body         any
		want         int
	}{
		{http.MethodPost, "/v1/runs", map[string]any{"scenario": "nope", "team_id": teamA}, http.StatusUnprocessableEntity},
		{http.MethodPost, "/v1/runs", map[string]any{"scenario": slug, "team_id": uuid.NewString()}, http.StatusUnprocessableEntity},
		{http.MethodPost, "/v1/runs", map[string]any{"scenario": slug}, http.StatusUnprocessableEntity},
		{http.MethodPost, "/v1/runs", map[string]any{"scenario": slug, "team_id": "x"}, http.StatusBadRequest},
		{http.MethodPost, "/v1/runs", map[string]any{"scenario": slug, "extra": 1}, http.StatusBadRequest},
		{http.MethodPost, "/v1/runs", map[string]any{"scenario": slug, "team_id": teamA, "duration_minutes": 5000}, http.StatusUnprocessableEntity},
		{http.MethodPost, "/v1/runs/" + uuid.NewString() + "/pause", nil, http.StatusNotImplemented},
		{http.MethodGet, "/v1/runs/not-a-uuid", nil, http.StatusBadRequest},
		{http.MethodGet, "/v1/runs/" + uuid.NewString(), nil, http.StatusNotFound},
		{http.MethodDelete, "/v1/runs/" + uuid.NewString(), nil, http.StatusNotFound},
	}
	for _, c := range cases {
		rec, body := do(t, srv, c.method, c.path, c.body)
		if rec.Code != c.want {
			t.Errorf("%s %s %v = %d %v, want %d", c.method, c.path, c.body, rec.Code, body, c.want)
		}
	}
}

func TestListRunsByTeam(t *testing.T) {
	srv, m, slug := newServer(t)
	for _, team := range []string{teamA, teamA, teamB} {
		if rec, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": slug, "team_id": team}); rec.Code != http.StatusAccepted {
			t.Fatalf("create = %d %v", rec.Code, body)
		}
	}
	m.Wait()
	_, body := do(t, srv, http.MethodGet, "/v1/runs?team_id="+teamA, nil)
	if runs, _ := body["runs"].([]any); len(runs) != 2 {
		t.Fatalf("team A runs = %v", body)
	}
	if rec, _ := do(t, srv, http.MethodGet, "/v1/runs?team_id=nope", nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad team filter = %d", rec.Code)
	}
}

func TestServesDashboard(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, "index.html"), []byte("<h1>dashboard</h1>"), 0o600)
	_ = os.WriteFile(filepath.Join(dir, "404.html"), []byte("missing"), 0o600)
	_ = os.Mkdir(filepath.Join(dir, "run"), 0o700)
	_ = os.WriteFile(filepath.Join(dir, "run", "index.html"), []byte("run page"), 0o600)

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	srv := New(log, m, st, Options{WebDir: dir, CORSOrigin: "http://localhost:3000"})

	for path, want := range map[string]struct {
		code int
		body string
	}{
		"/":           {200, "dashboard"},
		"/run/?id=x":  {200, "run page"},
		"/nope/":      {404, "missing"},
		"/etc/hosts":  {404, "missing"},
		"/v1/unknown": {404, "not found"},
	} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want.code || !strings.Contains(rec.Body.String(), want.body) {
			t.Errorf("GET %s = %d %q, want %d containing %q", path, rec.Code, rec.Body.String(), want.code, want.body)
		}
	}
	if rec, body := do(t, srv, http.MethodGet, "/v1/scenarios", nil); rec.Code != http.StatusOK || body["scenarios"] == nil {
		t.Errorf("API behind static files = %d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodOptions, "/v1/runs", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent || rec.Header().Get("Access-Control-Allow-Origin") != "http://localhost:3000" {
		t.Errorf("CORS preflight = %d %v", rec.Code, rec.Header())
	}
}
