package api

import (
	"errors"
	"net/http"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/coverage"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

// Coverage wires ATT&CK coverage reporting (Plan 22) into the API. It reads range events and names
// techniques from the atomics catalogue. The zero value (nil option) leaves the endpoints unregistered.
type Coverage struct {
	Events    telemetry.Querier
	Catalogue *atomics.Catalogue
}

func (s *Server) registerCoverage() {
	if s.opts.Coverage == nil {
		return
	}
	s.mux.HandleFunc("GET /v1/runs/{id}/coverage", s.authenticated(s.handleCoverage))
	s.mux.HandleFunc("GET /v1/runs/{id}/coverage/navigator", s.authenticated(s.handleCoverageNavigator))
}

// coverageReport resolves a run the caller may see, then computes its coverage.
func (s *Server) coverageReport(w http.ResponseWriter, r *http.Request) (store.Run, coverage.Report, bool) {
	id, ok := parseID(w, r)
	if !ok {
		return store.Run{}, coverage.Report{}, false
	}
	run, err := s.runs.Get(r.Context(), id)
	if err == nil && !principalFrom(r.Context()).CanSeeTeam(run.TeamID) {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "run not found")
		return store.Run{}, coverage.Report{}, false
	}
	if err != nil {
		s.internalError(w, err)
		return store.Run{}, coverage.Report{}, false
	}
	var sc scenario.Scenario
	for _, c := range s.runs.Scenarios() {
		if c.Slug == run.ScenarioSlug {
			sc = c
		}
	}
	var events []telemetry.Event
	if s.opts.Coverage.Events != nil {
		evs, err := s.opts.Coverage.Events.Query(r.Context(), telemetry.Filter{RunID: run.ID, Limit: telemetry.DefaultLimit})
		if err != nil {
			s.internalError(w, err)
			return store.Run{}, coverage.Report{}, false
		}
		events = evs
	}
	rep := coverage.Compute(sc.MitreTechniques, events, s.opts.Coverage.Catalogue)
	return run, rep, true
}

func (s *Server) handleCoverage(w http.ResponseWriter, r *http.Request) {
	_, rep, ok := s.coverageReport(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) handleCoverageNavigator(w http.ResponseWriter, r *http.Request) {
	run, rep, ok := s.coverageReport(w, r)
	if !ok {
		return
	}
	layer := coverage.NavigatorLayer("Haytham run "+run.ID.String(), rep)
	w.Header().Set("Content-Disposition", `attachment; filename="haytham-coverage.json"`)
	writeJSON(w, http.StatusOK, layer)
}
