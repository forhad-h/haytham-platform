package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/forhad-h/haytham-platform/internal/emulation"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
)

// Emulator drives a range's adversary emulation server (Plan 15).
type Emulator interface {
	InstallAgents(ctx context.Context, ns string, sc scenario.Scenario) ([]emulation.Install, error)
	Agents(ctx context.Context, ns string) ([]emulation.Agent, error)
	Adversaries(ctx context.Context, ns string) ([]emulation.Adversary, error)
	Operations(ctx context.Context, ns string) ([]emulation.Operation, error)
	StartOperation(ctx context.Context, ns, adversary, name string) (emulation.Operation, error)
}

func (s *Server) registerEmulation() {
	s.mux.HandleFunc("POST /v1/runs/{id}/emulation/agents", s.instructor(s.emulationHandler(func(w http.ResponseWriter, r *http.Request, run store.Run, sc scenario.Scenario) {
		res, err := s.opts.Emulator.InstallAgents(r.Context(), run.Namespace, sc)
		s.emulationResult(w, map[string]any{"installs": res}, err)
	})))
	s.mux.HandleFunc("GET /v1/runs/{id}/emulation/agents", s.instructor(s.emulationHandler(func(w http.ResponseWriter, r *http.Request, run store.Run, _ scenario.Scenario) {
		res, err := s.opts.Emulator.Agents(r.Context(), run.Namespace)
		s.emulationResult(w, map[string]any{"agents": res}, err)
	})))
	s.mux.HandleFunc("GET /v1/runs/{id}/emulation/adversaries", s.instructor(s.emulationHandler(func(w http.ResponseWriter, r *http.Request, run store.Run, sc scenario.Scenario) {
		res, err := s.opts.Emulator.Adversaries(r.Context(), run.Namespace)
		s.emulationResult(w, map[string]any{"adversaries": res, "suggested": sc.Emulation.Adversaries}, err)
	})))
	s.mux.HandleFunc("GET /v1/runs/{id}/emulation/operations", s.instructor(s.emulationHandler(func(w http.ResponseWriter, r *http.Request, run store.Run, _ scenario.Scenario) {
		res, err := s.opts.Emulator.Operations(r.Context(), run.Namespace)
		s.emulationResult(w, map[string]any{"operations": res}, err)
	})))
	s.mux.HandleFunc("POST /v1/runs/{id}/emulation/operations", s.instructor(s.emulationHandler(func(w http.ResponseWriter, r *http.Request, run store.Run, _ scenario.Scenario) {
		var req struct {
			Adversary string `json:"adversary"`
			Name      string `json:"name"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil || req.Adversary == "" {
			writeError(w, http.StatusBadRequest, "body must be {\"adversary\": \"<name or id>\"}")
			return
		}
		op, err := s.opts.Emulator.StartOperation(r.Context(), run.Namespace, req.Adversary, req.Name)
		if errors.Is(err, emulation.ErrUnknownAdversary) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if err != nil {
			s.emulationResult(w, nil, err)
			return
		}
		writeJSON(w, http.StatusCreated, op)
	})))
}

// emulationHandler resolves the run and its scenario and checks the run can take emulation commands.
func (s *Server) emulationHandler(h func(http.ResponseWriter, *http.Request, store.Run, scenario.Scenario)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.opts.Emulator == nil {
			writeError(w, http.StatusNotImplemented, "adversary emulation is off (start the orchestrator with --caldera-image)")
			return
		}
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
		var sc scenario.Scenario
		for _, c := range s.runs.Scenarios() {
			if c.Slug == run.ScenarioSlug {
				sc = c
			}
		}
		if sc.Emulation == nil {
			writeError(w, http.StatusConflict, "this run's scenario has no adversary emulation")
			return
		}
		if run.Status != store.StatusRunning {
			writeError(w, http.StatusConflict, "the run is not running")
			return
		}
		h(w, r, run, sc)
	}
}

func (s *Server) emulationResult(w http.ResponseWriter, body any, err error) {
	switch {
	case errors.Is(err, emulation.ErrNoEmulation):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		s.log.Error("emulation request failed", "err", err)
		writeError(w, http.StatusBadGateway, "the range's Caldera server did not answer: "+err.Error())
	default:
		writeJSON(w, http.StatusOK, body)
	}
}
