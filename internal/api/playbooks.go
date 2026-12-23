package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/forhad-h/haytham-platform/internal/playbook"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

// PlaybookRunner runs an attack playbook against a run (Plan 17).
type PlaybookRunner interface {
	Run(ctx context.Context, ns string, sc scenario.Scenario, pb playbook.Playbook) (playbook.Result, error)
}

// PlaybookService bundles the playbook catalogue and runner for the API.
type PlaybookService struct {
	Catalogue *playbook.Catalogue
	PlaybookRunner
}

func (s *Server) registerPlaybooks() {
	if s.opts.Playbooks == nil {
		return
	}
	s.mux.HandleFunc("GET /v1/playbooks", s.authenticated(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, s.opts.Playbooks.Catalogue)
	}))
	s.mux.HandleFunc("POST /v1/runs/{id}/playbooks", s.instructor(s.handleRunPlaybook))
}

func (s *Server) handleRunPlaybook(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	run, err := s.runs.Get(r.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "run not found")
		return
	}
	if err != nil {
		s.internalError(w, err)
		return
	}
	if run.Status != store.StatusRunning {
		writeError(w, http.StatusConflict, "the run is not running")
		return
	}
	var req struct {
		Playbook string `json:"playbook"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil || req.Playbook == "" {
		writeError(w, http.StatusBadRequest, `body must be {"playbook": "<id>"}`)
		return
	}
	pb, ok := s.opts.Playbooks.Catalogue.Playbook(req.Playbook)
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown playbook "+req.Playbook)
		return
	}
	var sc scenario.Scenario
	for _, c := range s.runs.Scenarios() {
		if c.Slug == run.ScenarioSlug {
			sc = c
		}
	}
	res, err := s.opts.Playbooks.Run(r.Context(), run.Namespace, sc, pb)
	if errors.Is(err, playbook.ErrNeedsEmulation) {
		writeError(w, http.StatusConflict, err.Error())
		return
	}
	if err != nil {
		s.log.Error("playbook run failed", "err", err)
		writeError(w, http.StatusBadGateway, "the playbook could not finish: "+err.Error())
		return
	}
	s.recordEvents(r.Context(), telemetry.PlaybookEvent(run.ID, pb.ID, true, res.Completed, len(res.Steps)))
	writeJSON(w, http.StatusOK, res)
}
