package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/identity"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

// fakeVerifier accepts tokens named in its map.
type fakeVerifier map[string]identity.Claims

func (f fakeVerifier) Verify(_ context.Context, raw string) (identity.Claims, error) {
	c, ok := f[raw]
	if !ok {
		return identity.Claims{}, errors.New("unknown token")
	}
	return c, nil
}

var tokens = fakeVerifier{
	"instructor": {Subject: "sub-i", Username: "ines", Roles: []string{"instructor", "offline_access"}},
	"alice":      {Subject: "sub-a", Username: "alice", Roles: []string{"trainee"}},
	"bob":        {Subject: "sub-b", Username: "bob", Roles: []string{"trainee"}},
	"nobody":     {Subject: "sub-n", Username: "nobody", Roles: []string{"offline_access"}},
}

type authEnv struct {
	t    *testing.T
	srv  *Server
	m    *orchestrator.Manager
	slug string
}

func newAuthEnv(t *testing.T) *authEnv {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	srv := New(log, m, st, Options{Auth: Auth{Verifier: tokens, Issuer: "http://kc/realms/haytham", ClientID: "haytham-web"}})
	return &authEnv{t: t, srv: srv, m: m, slug: sc.Slug}
}

// call makes a request as token ("" for none) and decodes the JSON answer.
func (e *authEnv) call(token, method, path string, body any) (int, map[string]any) {
	e.t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	e.srv.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func (e *authEnv) must(want int, token, method, path string, body any) map[string]any {
	e.t.Helper()
	code, out := e.call(token, method, path, body)
	if code != want {
		e.t.Fatalf("%s %s as %q = %d %v, want %d", method, path, token, code, out, want)
	}
	return out
}

func TestAuthRequired(t *testing.T) {
	e := newAuthEnv(t)
	for _, path := range []string{"/v1/me", "/v1/scenarios", "/v1/runs", "/v1/teams", "/v1/users"} {
		e.must(http.StatusUnauthorized, "", http.MethodGet, path, nil)
		e.must(http.StatusUnauthorized, "forged", http.MethodGet, path, nil)
	}
	e.must(http.StatusForbidden, "nobody", http.MethodGet, "/v1/me", nil)
	// Health and config stay public so probes and the login page work.
	e.must(http.StatusOK, "", http.MethodGet, "/healthz", nil)
	cfg := e.must(http.StatusOK, "", http.MethodGet, "/v1/config", nil)
	if cfg["auth"] != "oidc" || cfg["client_id"] != "haytham-web" || cfg["issuer"] != "http://kc/realms/haytham" {
		t.Fatalf("config = %v", cfg)
	}
}

func TestRolesAndTeamScoping(t *testing.T) {
	e := newAuthEnv(t)

	me := e.must(http.StatusOK, "alice", http.MethodGet, "/v1/me", nil)
	if me["role"] != "trainee" || me["user"].(map[string]any)["username"] != "alice" {
		t.Fatalf("me = %v", me)
	}
	if me := e.must(http.StatusOK, "instructor", http.MethodGet, "/v1/me", nil); me["role"] != "instructor" {
		t.Fatalf("instructor me = %v", me)
	}

	// Only instructors manage teams.
	e.must(http.StatusForbidden, "alice", http.MethodPost, "/v1/teams", map[string]any{"name": "red"})
	red := e.must(http.StatusCreated, "instructor", http.MethodPost, "/v1/teams", map[string]any{"name": "red"})
	blue := e.must(http.StatusCreated, "instructor", http.MethodPost, "/v1/teams", map[string]any{"name": "blue"})
	e.must(http.StatusConflict, "instructor", http.MethodPost, "/v1/teams", map[string]any{"name": "red"})
	e.must(http.StatusUnprocessableEntity, "instructor", http.MethodPost, "/v1/teams", map[string]any{"name": "  "})
	redID, blueID := red["id"].(string), blue["id"].(string)

	// Alice has logged in already; Bob is added before his first login and claims the membership then.
	e.must(http.StatusForbidden, "alice", http.MethodPost, "/v1/teams/"+redID+"/members", map[string]any{"username": "alice"})
	e.must(http.StatusOK, "instructor", http.MethodPost, "/v1/teams/"+redID+"/members", map[string]any{"username": "alice"})
	team := e.must(http.StatusOK, "instructor", http.MethodPost, "/v1/teams/"+blueID+"/members", map[string]any{"username": "bob"})
	if members := team["members"].([]any); len(members) != 1 {
		t.Fatalf("blue members = %v", members)
	}
	e.must(http.StatusNotFound, "instructor", http.MethodPost, "/v1/teams/"+uuid.NewString()+"/members", map[string]any{"username": "bob"})

	if teams := e.must(http.StatusOK, "alice", http.MethodGet, "/v1/teams", nil)["teams"].([]any); len(teams) != 1 ||
		teams[0].(map[string]any)["name"] != "red" {
		t.Fatalf("alice's teams = %v", teams)
	}
	if teams := e.must(http.StatusOK, "bob", http.MethodGet, "/v1/teams", nil)["teams"].([]any); len(teams) != 1 ||
		teams[0].(map[string]any)["name"] != "blue" {
		t.Fatalf("bob's teams = %v", teams)
	}
	if teams := e.must(http.StatusOK, "instructor", http.MethodGet, "/v1/teams", nil)["teams"].([]any); len(teams) != 2 {
		t.Fatalf("instructor's teams = %v", teams)
	}
	e.must(http.StatusNotFound, "bob", http.MethodGet, "/v1/teams/"+redID, nil)
	e.must(http.StatusOK, "alice", http.MethodGet, "/v1/teams/"+redID, nil)
	e.must(http.StatusForbidden, "alice", http.MethodGet, "/v1/users", nil)
	if users := e.must(http.StatusOK, "instructor", http.MethodGet, "/v1/users", nil)["users"].([]any); len(users) != 3 {
		t.Fatalf("users = %v", users)
	}

	// Only instructors launch and tear down; trainees see only their team's runs.
	e.must(http.StatusForbidden, "alice", http.MethodPost, "/v1/runs", map[string]any{"scenario": e.slug, "team_id": redID})
	redRun := e.must(http.StatusAccepted, "instructor", http.MethodPost, "/v1/runs", map[string]any{"scenario": e.slug, "team_id": redID})
	e.must(http.StatusAccepted, "instructor", http.MethodPost, "/v1/runs", map[string]any{"scenario": e.slug, "team_id": blueID})
	e.m.Wait()
	runID := redRun["id"].(string)

	if runs := e.must(http.StatusOK, "alice", http.MethodGet, "/v1/runs", nil)["runs"].([]any); len(runs) != 1 ||
		runs[0].(map[string]any)["id"] != runID {
		t.Fatalf("alice's runs = %v", runs)
	}
	if runs := e.must(http.StatusOK, "alice", http.MethodGet, "/v1/runs?team_id="+blueID, nil)["runs"].([]any); len(runs) != 0 {
		t.Fatalf("alice asking for blue's runs = %v", runs)
	}
	if runs := e.must(http.StatusOK, "instructor", http.MethodGet, "/v1/runs", nil)["runs"].([]any); len(runs) != 2 {
		t.Fatalf("instructor's runs = %v", runs)
	}
	e.must(http.StatusOK, "alice", http.MethodGet, "/v1/runs/"+runID, nil)
	e.must(http.StatusNotFound, "bob", http.MethodGet, "/v1/runs/"+runID, nil)
	e.must(http.StatusForbidden, "alice", http.MethodDelete, "/v1/runs/"+runID, nil)
	e.must(http.StatusAccepted, "instructor", http.MethodDelete, "/v1/runs/"+runID, nil)

	// Removing Bob from blue hides blue's run from him on his next request.
	bobID := ""
	for _, u := range e.must(http.StatusOK, "instructor", http.MethodGet, "/v1/users", nil)["users"].([]any) {
		if u.(map[string]any)["username"] == "bob" {
			bobID = u.(map[string]any)["id"].(string)
		}
	}
	e.must(http.StatusNoContent, "instructor", http.MethodDelete, "/v1/teams/"+blueID+"/members/"+bobID, nil)
	if runs := e.must(http.StatusOK, "bob", http.MethodGet, "/v1/runs", nil)["runs"].([]any); len(runs) != 0 {
		t.Fatalf("bob's runs after removal = %v", runs)
	}
}

func TestDevModeIsInstructor(t *testing.T) {
	srv, _, _ := newServer(t)
	rec, body := do(t, srv, http.MethodGet, "/v1/me", nil)
	if rec.Code != http.StatusOK || body["role"] != "instructor" || body["dev"] != true {
		t.Fatalf("dev me = %d %v", rec.Code, body)
	}
	if _, cfg := do(t, srv, http.MethodGet, "/v1/config", nil); cfg["auth"] != "none" {
		t.Fatalf("dev config = %v", cfg)
	}
}
