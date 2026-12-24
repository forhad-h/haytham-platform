package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"

	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/scoring"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

// Scoring wires the real-time scoring engine (Plan 20) into the API. The zero value (nil option) leaves
// the scoring endpoints unregistered.
type Scoring struct {
	Engine     *scoring.Engine
	Store      store.Store
	Events     telemetry.Querier
	Detections scoring.DetectionReader
	Components scoring.ComponentWriter
	Sink       telemetry.Sink
}

func (s *Server) registerScoring() {
	if s.opts.Scoring == nil {
		return
	}
	s.mux.HandleFunc("GET /v1/runs/{id}/score", s.authenticated(s.handleScore))
	s.mux.HandleFunc("POST /v1/runs/{id}/flags", s.authenticated(s.handleSubmitFlag))
}

// objectiveView reports an objective and whether its flag has been captured.
type objectiveView struct {
	scenario.Objective
	Completed bool `json:"completed"`
}

type scoreView struct {
	Score      int                 `json:"score"`
	Components []scoring.Component `json:"components"`
	Objectives []objectiveView     `json:"objectives"`
	FlagsTotal int                 `json:"flags_total"`
}

// score computes a run's score, persists it, and returns the view.
func (s *Server) score(ctx context.Context, run store.Run, sc scenario.Scenario) (scoreView, error) {
	var events []telemetry.Event
	if s.opts.Scoring.Events != nil {
		evs, err := s.opts.Scoring.Events.Query(ctx, telemetry.Filter{RunID: run.ID, Limit: telemetry.DefaultLimit})
		if err != nil {
			return scoreView{}, err
		}
		events = evs
	}
	var dets []scoring.Detection
	if s.opts.Scoring.Detections != nil {
		ds, err := s.opts.Scoring.Detections.Detections(ctx, run.ID)
		if err != nil {
			return scoreView{}, err
		}
		dets = ds
	}
	res := s.opts.Scoring.Engine.Score(scoring.Input{Run: run, Scenario: sc, Events: events, Detections: dets})

	// Persist the score and components; a read keeps the stored run in step with the live computation.
	if run.Score != res.Score {
		run.Score = res.Score
		if err := s.opts.Scoring.Store.UpdateRun(ctx, run); err != nil {
			s.log.Warn("persist run score", "err", err)
		}
	}
	if s.opts.Scoring.Components != nil {
		if err := s.opts.Scoring.Components.SaveComponents(ctx, run.ID, res.Components); err != nil {
			s.log.Warn("persist scoring components", "err", err)
		}
	}

	captured := map[string]bool{}
	byID := map[string]scenario.Flag{}
	for _, f := range sc.Flags {
		byID[f.ID] = f
	}
	for _, id := range run.FlagsCaptured {
		if f, ok := byID[id]; ok {
			captured[f.Objective] = true
		}
	}
	objs := make([]objectiveView, 0, len(sc.Objectives))
	for _, o := range sc.Objectives {
		objs = append(objs, objectiveView{Objective: o, Completed: captured[o.ID]})
	}
	return scoreView{Score: res.Score, Components: res.Components, Objectives: objs, FlagsTotal: len(sc.Flags)}, nil
}

// scoreRun resolves a run the caller may see and its scenario.
func (s *Server) scoreRun(w http.ResponseWriter, r *http.Request) (store.Run, scenario.Scenario, bool) {
	id, ok := parseID(w, r)
	if !ok {
		return store.Run{}, scenario.Scenario{}, false
	}
	run, err := s.runs.Get(r.Context(), id)
	if err == nil && !principalFrom(r.Context()).CanSeeTeam(run.TeamID) {
		err = store.ErrNotFound
	}
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "run not found")
		return store.Run{}, scenario.Scenario{}, false
	}
	if err != nil {
		s.internalError(w, err)
		return store.Run{}, scenario.Scenario{}, false
	}
	var sc scenario.Scenario
	for _, c := range s.runs.Scenarios() {
		if c.Slug == run.ScenarioSlug {
			sc = c
		}
	}
	return run, sc, true
}

func (s *Server) handleScore(w http.ResponseWriter, r *http.Request) {
	run, sc, ok := s.scoreRun(w, r)
	if !ok {
		return
	}
	view, err := s.score(r.Context(), run, sc)
	if err != nil {
		s.internalError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleSubmitFlag(w http.ResponseWriter, r *http.Request) {
	run, sc, ok := s.scoreRun(w, r)
	if !ok {
		return
	}
	if run.Status != store.StatusRunning {
		writeError(w, http.StatusConflict, "the run is not running")
		return
	}
	var req struct {
		Flag string `json:"flag"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil || req.Flag == "" {
		writeError(w, http.StatusBadRequest, `body must be {"flag": "<value>"}`)
		return
	}
	sum := sha256.Sum256([]byte(req.Flag))
	digest := hex.EncodeToString(sum[:])

	var matched *scenario.Flag
	for i := range sc.Flags {
		if sc.Flags[i].SHA256 == digest {
			matched = &sc.Flags[i]
			break
		}
	}
	resp := map[string]any{"captured": false}
	if matched == nil {
		writeJSON(w, http.StatusOK, resp) // wrong flag: not an error, just no capture
		return
	}
	resp["captured"] = true
	resp["objective"] = matched.Objective
	if slices.Contains(run.FlagsCaptured, matched.ID) {
		resp["already"] = true
	} else {
		run.FlagsCaptured = append(run.FlagsCaptured, matched.ID)
		if err := s.opts.Scoring.Store.UpdateRun(r.Context(), run); err != nil {
			s.internalError(w, err)
			return
		}
		if s.opts.Scoring.Sink != nil {
			if err := s.opts.Scoring.Sink.Emit(r.Context(), telemetry.FlagCaptureEvent(run.ID, matched.Objective, matched.ID)); err != nil {
				s.log.Warn("emit flag-capture event", "err", err)
			}
		}
	}
	view, err := s.score(r.Context(), run, sc)
	if err != nil {
		s.internalError(w, err)
		return
	}
	resp["score"] = view.Score
	writeJSON(w, http.StatusOK, resp)
}
