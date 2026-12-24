package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
)

// AtomicRunner runs Atomic Red Team-style tests in a range host (Plan 16).
type AtomicRunner interface {
	Run(ctx context.Context, ns, host, atomicID string) (atomics.Result, error)
}

func (s *Server) registerAtomics() {
	if s.opts.Atomics == nil {
		return
	}
	s.mux.HandleFunc("GET /v1/atomics", s.authenticated(s.handleAtomicCatalogue))
	s.mux.HandleFunc("GET /v1/runs/{id}/atomics", s.instructor(s.handleRunAtomics(s.handleListRunAtomics)))
	s.mux.HandleFunc("POST /v1/runs/{id}/atomics", s.instructor(s.handleRunAtomics(s.handleRunAtomic)))
}

func (s *Server) handleAtomicCatalogue(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, s.opts.Atomics.Catalogue)
}

// handleRunAtomics resolves a running run and its scenario before an atomics handler.
func (s *Server) handleRunAtomics(h func(http.ResponseWriter, *http.Request, store.Run, scenario.Scenario)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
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
		if run.Status != store.StatusRunning {
			writeError(w, http.StatusConflict, "the run is not running")
			return
		}
		h(w, r, run, sc)
	}
}

type atomicView struct {
	atomics.Atomic
	Suggested bool `json:"suggested"`
}

func (s *Server) handleListRunAtomics(w http.ResponseWriter, _ *http.Request, _ store.Run, sc scenario.Scenario) {
	cat := s.opts.Atomics.Catalogue
	suggested := map[string]bool{}
	for _, a := range cat.ForTechniques(sc.MitreTechniques) {
		suggested[a.ID] = true
	}
	views := make([]atomicView, 0, len(cat.Atomics))
	for _, a := range cat.Atomics {
		views = append(views, atomicView{Atomic: a, Suggested: suggested[a.ID]})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"techniques":          cat.Techniques,
		"atomics":             views,
		"scenario_techniques": orEmpty(sc.MitreTechniques),
		"hosts":               atomicHosts(sc),
	})
}

func (s *Server) handleRunAtomic(w http.ResponseWriter, r *http.Request, run store.Run, sc scenario.Scenario) {
	var req struct {
		Host   string `json:"host"`
		Atomic string `json:"atomic"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil || req.Host == "" || req.Atomic == "" {
		writeError(w, http.StatusBadRequest, `body must be {"host": "<name>", "atomic": "<id>"}`)
		return
	}
	if _, ok := s.opts.Atomics.Catalogue.Atomic(req.Atomic); !ok {
		writeError(w, http.StatusBadRequest, "unknown atomic "+req.Atomic)
		return
	}
	if !slices.Contains(atomicHosts(sc), req.Host) {
		writeError(w, http.StatusBadRequest, "atomics run only on this scenario's container hosts or the attacker box")
		return
	}
	res, err := s.opts.Atomics.Run(r.Context(), run.Namespace, req.Host, req.Atomic)
	if err != nil {
		s.log.Error("atomic run failed", "err", err)
		writeError(w, http.StatusBadGateway, "could not run the test on the host: "+err.Error())
		return
	}
	s.recordAtomic(r.Context(), run.ID, res.Host, res.Atomic, res.Technique, res.Succeeded, res.CleanedUp, res.ExitCode)
	writeJSON(w, http.StatusOK, res)
}

// atomicHosts lists the hosts an atomic may run on: the scenario's container hosts and the attacker box.
// VM hosts are excluded (no exec), as are the Caldera server and traffic generators.
func atomicHosts(sc scenario.Scenario) []string {
	hosts := []string{rangeprov.AttackerHost}
	for _, h := range sc.Hosts {
		if !h.IsVM() {
			hosts = append(hosts, h.Name)
		}
	}
	slices.Sort(hosts)
	return hosts
}

func orEmpty(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
