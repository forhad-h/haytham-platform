// Package api implements the orchestrator's HTTP API.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/version"
)

// Runs is the run lifecycle the API exposes. *orchestrator.Manager implements it.
type Runs interface {
	Scenarios() []scenario.Scenario
	Launch(ctx context.Context, slug string, team uuid.UUID) (store.Run, error)
	Get(ctx context.Context, id uuid.UUID) (store.Run, error)
	List(ctx context.Context) ([]store.Run, error)
	Teardown(ctx context.Context, id uuid.UUID) (store.Run, error)
}

// Server is the orchestrator HTTP API.
type Server struct {
	log  *slog.Logger
	runs Runs
	mux  *http.ServeMux
}

// New builds a Server with all routes registered.
func New(log *slog.Logger, runs Runs) *Server {
	s := &Server{log: log, runs: runs, mux: http.NewServeMux()}
	s.mux.HandleFunc("GET /healthz", s.handleHealth)
	s.mux.HandleFunc("GET /v1/scenarios", s.handleScenarios)
	s.mux.HandleFunc("GET /v1/runs", s.handleListRuns)
	s.mux.HandleFunc("POST /v1/runs", s.handleCreateRun)
	s.mux.HandleFunc("GET /v1/runs/{id}", s.handleGetRun)
	s.mux.HandleFunc("DELETE /v1/runs/{id}", s.handleDeleteRun)
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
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
}

func (s *Server) handleScenarios(w http.ResponseWriter, _ *http.Request) {
	list := s.runs.Scenarios()
	out := make([]scenarioView, 0, len(list))
	for _, sc := range list {
		hosts := make([]string, 0, len(sc.Hosts))
		for _, h := range sc.Hosts {
			hosts = append(hosts, h.Name)
		}
		out = append(out, scenarioView{
			Slug: sc.Slug, Name: sc.Name, Description: sc.Description, Difficulty: sc.Difficulty,
			Category: sc.Category, DurationMinutes: sc.DurationMinutes, MitreTechniques: sc.MitreTechniques,
			Objectives: sc.Objectives, Hosts: hosts,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"scenarios": out})
}

func (s *Server) handleListRuns(w http.ResponseWriter, r *http.Request) {
	runs, err := s.runs.List(r.Context())
	if err != nil {
		s.internalError(w, err)
		return
	}
	if runs == nil {
		runs = []store.Run{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": runs})
}

type createRunRequest struct {
	Scenario string    `json:"scenario"`
	TeamID   uuid.UUID `json:"team_id"`
}

func (s *Server) handleCreateRun(w http.ResponseWriter, r *http.Request) {
	var req createRunRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body: "+err.Error())
		return
	}
	run, err := s.runs.Launch(r.Context(), req.Scenario, req.TeamID)
	switch {
	case errors.Is(err, orchestrator.ErrUnknownScenario), errors.Is(err, orchestrator.ErrInvalidTeam):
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
