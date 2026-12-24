// Package api implements the orchestrator's HTTP API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/console"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/policy"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/version"
)

// Runs is the run lifecycle the API exposes. *orchestrator.Manager implements it.
type Runs interface {
	Scenarios() []scenario.Scenario
	// Launch starts a run; duration zero means the scenario's own duration.
	Launch(ctx context.Context, slug string, team uuid.UUID, duration time.Duration) (store.Run, error)
	Get(ctx context.Context, id uuid.UUID) (store.Run, error)
	List(ctx context.Context) ([]store.Run, error)
	Teardown(ctx context.Context, id uuid.UUID) (store.Run, error)
	Pause(ctx context.Context, id uuid.UUID) (store.Run, error)
	Resume(ctx context.Context, id uuid.UUID) (store.Run, error)
}

// Server is the orchestrator HTTP API.
type Server struct {
	log   *slog.Logger
	runs  Runs
	ident store.Identity
	mux   *http.ServeMux
	opts  Options
}

// Options configure optional parts of the server.
type Options struct {
	// WebDir, when set, is a directory of static files (the exported dashboard) served at /.
	WebDir string
	// CORSOrigin, when set, is allowed to call the API from a browser (for `next dev`).
	CORSOrigin string
	// Auth configures authentication; the zero value turns it off.
	Auth Auth
	// Terminal enables the in-browser terminal and its audit log.
	Terminal *Terminal
	// VNC enables the consoles of VM hosts.
	VNC console.VNC
	// Emulator enables adversary emulation commands (Plan 15).
	Emulator Emulator
	// Atomics enables Atomic Red Team-style technique tests (Plan 16).
	Atomics *AtomicService
	// Playbooks enables attack playbooks (Plan 17).
	Playbooks *PlaybookService
	// Telemetry enables the range event pipeline and its endpoints (Plan 18).
	Telemetry *Telemetry
	// Scoring enables the real-time scoring engine and its endpoints (Plan 20).
	Scoring *Scoring
	// Coverage enables ATT&CK coverage reporting and Navigator export (Plan 22).
	Coverage *Coverage
	// ImagePolicy is the range image allow-list enforced at run creation (Plan 27). The zero value
	// allows every registry and only warns on unpinned images.
	ImagePolicy policy.ImagePolicy
}

// New builds a Server with all routes registered.
func New(log *slog.Logger, runs Runs, ident store.Identity, opts ...Options) *Server {
	s := &Server{log: log, runs: runs, ident: ident, mux: http.NewServeMux()}
	if len(opts) > 0 {
		s.opts = opts[0]
	}
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /v1/config", s.handleConfig)
	s.mux.HandleFunc("GET /v1/me", s.authenticated(s.handleMe))
	s.mux.HandleFunc("GET /v1/scenarios", s.authenticated(s.handleScenarios))
	s.mux.HandleFunc("GET /v1/runs", s.authenticated(s.handleListRuns))
	s.mux.HandleFunc("POST /v1/runs", s.instructor(s.handleCreateRun))
	s.mux.HandleFunc("GET /v1/runs/{id}", s.authenticated(s.handleGetRun))
	s.mux.HandleFunc("DELETE /v1/runs/{id}", s.instructor(s.handleDeleteRun))
	s.mux.HandleFunc("POST /v1/runs/{id}/pause", s.instructor(s.handleRunAction(Runs.Pause)))
	s.mux.HandleFunc("POST /v1/runs/{id}/resume", s.instructor(s.handleRunAction(Runs.Resume)))
	s.mux.HandleFunc("GET /v1/runs/{id}/terminal", s.authenticated(s.handleTerminal))
	s.mux.HandleFunc("GET /v1/runs/{id}/hosts/{host}/vnc", s.authenticated(s.handleVNC))
	s.mux.HandleFunc("GET /v1/runs/{id}/sessions", s.instructor(s.handleListSessions))
	s.mux.HandleFunc("GET /v1/runs/{id}/sessions/{session}", s.instructor(s.handleGetSession))
	s.mux.HandleFunc("POST /v1/runs/{id}/sessions/{session}/annotations", s.instructor(s.handleAnnotateSession))
	s.registerEmulation()
	s.registerAtomics()
	s.registerPlaybooks()
	s.registerEvents()
	s.registerScoring()
	s.registerCoverage()
	s.registerAuthoring()
	s.registerCatalogue()
	s.registerReport()
	s.mux.HandleFunc("GET /v1/teams", s.authenticated(s.handleListTeams))
	s.mux.HandleFunc("POST /v1/teams", s.instructor(s.handleCreateTeam))
	s.mux.HandleFunc("GET /v1/teams/{id}", s.authenticated(s.handleGetTeam))
	s.mux.HandleFunc("POST /v1/teams/{id}/members", s.instructor(s.handleAddMember))
	s.mux.HandleFunc("DELETE /v1/teams/{id}/members/{user}", s.instructor(s.handleRemoveMember))
	s.mux.HandleFunc("GET /v1/users", s.instructor(s.handleListUsers))
	if s.opts.WebDir != "" {
		s.mux.Handle("GET /", staticFiles(s.opts.WebDir))
	}
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if o := s.opts.CORSOrigin; o != "" && r.Header.Get("Origin") == o {
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", o)
		h.Set("Access-Control-Allow-Methods", "GET, POST, DELETE, OPTIONS")
		h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
		h.Add("Vary", "Origin")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
	}
	s.mux.ServeHTTP(w, r)
}

// staticFiles serves the exported dashboard. Unknown paths get the export's 404 page.
func staticFiles(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/") {
			writeError(w, http.StatusNotFound, "not found")
			return
		}
		name := filepath.Join(dir, filepath.FromSlash(path.Clean("/"+r.URL.Path)))
		if info, err := os.Stat(name); err != nil || (info.IsDir() && !exists(filepath.Join(name, "index.html"))) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			if b, err := os.ReadFile(filepath.Join(dir, "404.html")); err == nil {
				_, _ = w.Write(b)
			}
			return
		}
		fs.ServeHTTP(w, r)
	})
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"status":  "ok",
		"version": version.String(),
	})
}

type scenarioView struct {
	Slug            string               `json:"slug"`
	Name            string               `json:"name"`
	Description     string               `json:"description,omitempty"`
	Difficulty      string               `json:"difficulty"`
	Category        string               `json:"category"`
	DurationMinutes int                  `json:"duration_minutes"`
	MitreTechniques []string             `json:"mitre_techniques"`
	Objectives      []scenario.Objective `json:"objectives"`
	Hosts           []string             `json:"hosts"`
	VMHosts         []string             `json:"vm_hosts"`
	Networks        []string             `json:"networks"`
	Version         string               `json:"version"`
}

// viewOf builds the list view of a scenario, including its content version (Plan 24).
func viewOf(sc scenario.Scenario) scenarioView {
	hosts := make([]string, 0, len(sc.Hosts))
	vms := []string{}
	for _, h := range sc.Hosts {
		hosts = append(hosts, h.Name)
		if h.IsVM() {
			vms = append(vms, h.Name)
		}
	}
	_, version := canonicalScenario(sc)
	return scenarioView{
		Slug: sc.Slug, Name: sc.Name, Description: sc.Description, Difficulty: sc.Difficulty,
		Category: sc.Category, DurationMinutes: sc.DurationMinutes, MitreTechniques: sc.MitreTechniques,
		Objectives: sc.Objectives, Hosts: hosts, VMHosts: vms, Networks: sc.NetworkNames(), Version: version,
	}
}

func (s *Server) handleScenarios(w http.ResponseWriter, _ *http.Request) {
	list := s.runs.Scenarios()
	out := make([]scenarioView, 0, len(list))
	for _, sc := range list {
		out = append(out, viewOf(sc))
	}
	writeJSON(w, http.StatusOK, map[string]any{"scenarios": out})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	var team uuid.UUID
	if v := r.URL.Query().Get("team_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			writeError(w, http.StatusBadRequest, "team_id must be a UUID")
			return
		}
		team = id
	}
	runs, err := s.runs.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	p := principalFrom(r.Context())
	out := make([]store.Run, 0, len(runs))
	for _, run := range runs {
		if (team == uuid.Nil || run.TeamID == team) && p.CanSeeTeam(run.TeamID) {
			out = append(out, run)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": out})
}

type createRunRequest struct {
	Scenario string    `json:"scenario"`
	TeamID   uuid.UUID `json:"team_id"`
	// DurationMinutes overrides the scenario's duration (1 to 1440).
	DurationMinutes int `json:"duration_minutes,omitempty"`
}

func (s *Server) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	var req createRunRequest
	if !decode(w, r, &req) {
		return
	}
	if req.TeamID != uuid.Nil {
		if _, err := s.ident.GetTeam(r.Context(), req.TeamID); errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusUnprocessableEntity, "unknown team")
			return
		} else if err != nil {
			s.internalError(w, err)
			return
		}
	}
	// Enforce the range image allow-list before provisioning (Plan 27): a scenario whose images are off
	// the list never reaches the cluster.
	if sc, ok := s.findScenario(req.Scenario); ok {
		if findings := s.opts.ImagePolicy.Evaluate(sc); policy.Denied(findings) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{
				"error": "scenario violates the range image policy", "policy": findings,
			})
			return
		}
	}
	run, err := s.runs.Launch(r.Context(), req.Scenario, req.TeamID, time.Duration(req.DurationMinutes)*time.Minute)
	switch {
	case errors.Is(err, orchestrator.ErrUnknownScenario), errors.Is(err, orchestrator.ErrInvalidTeam),
		errors.Is(err, orchestrator.ErrInvalidDuration):
		writeError(w, http.StatusUnprocessableEntity, err.Error())
	case err != nil:
		s.internalError(w, err)
	default:
		w.Header().Set("Location", "/v1/runs/"+run.ID.String())
		writeJSON(w, http.StatusAccepted, run)
	}
}

func (s *Server) handleGetRun(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	run, err := s.runs.Get(r.Context(), id)
	if err == nil && !principalFrom(r.Context()).CanSeeTeam(run.TeamID) {
		err = store.ErrNotFound // do not reveal other teams' runs
	}
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "run not found")
	case err != nil:
		s.internalError(w, err)
	default:
		writeJSON(w, http.StatusOK, run)
	}
}

func (s *Server) handleDeleteRun(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	run, err := s.runs.Teardown(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "run not found")
	case errors.Is(err, orchestrator.ErrRunEnded):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		s.internalError(w, err)
	default:
		writeJSON(w, http.StatusAccepted, run)
	}
}

// handleRunAction serves pause and resume.
func (s *Server) handleRunAction(action func(Runs, context.Context, uuid.UUID) (store.Run, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := parseID(w, r)
		if !ok {
			return
		}
		run, err := action(s.runs, r.Context(), id)
		switch {
		case errors.Is(err, store.ErrNotFound):
			writeError(w, http.StatusNotFound, "run not found")
		case errors.Is(err, orchestrator.ErrNotSupported):
			writeError(w, http.StatusNotImplemented, err.Error())
		case errors.Is(err, orchestrator.ErrBadState), errors.Is(err, orchestrator.ErrRunEnded):
			writeError(w, http.StatusConflict, fmt.Sprintf("run is %s: %v", run.Status, err))
		case err != nil:
			s.internalError(w, err)
		default:
			writeJSON(w, http.StatusAccepted, run)
		}
	}
}

func parseID(w http.ResponseWriter, r *http.Request) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue("id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "run id must be a UUID")
		return uuid.Nil, false
	}
	return id, true
}

func (s *Server) internalError(w http.ResponseWriter, err error) {
	s.log.Error("request failed", "err", err)
	writeError(w, http.StatusInternalServerError, "internal error")
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
