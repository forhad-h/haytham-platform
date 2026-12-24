package api

import (
	"net/http"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/coverage"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
	"github.com/forhad-h/haytham-platform/internal/terminal"
)

// registerReport adds the after-action report endpoint (Plan 26). It aggregates a run's score, ATT&CK
// coverage, event activity, captured flags and recorded sessions into one instructor-facing document the
// dashboard renders and prints to PDF. Each section is included only when its subsystem is configured, so
// the report degrades gracefully on a minimal deployment.
func (s *Server) registerReport() {
	s.mux.HandleFunc("GET /v1/runs/{id}/report", s.instructor(s.handleRunReport))
}

type reportSummary struct {
	Scenario   string     `json:"scenario"`
	Name       string     `json:"name"`
	Difficulty string     `json:"difficulty"`
	Category   string     `json:"category"`
	Status     string     `json:"status"`
	TeamID     string     `json:"team_id,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
	DurationS  int64      `json:"duration_seconds,omitempty"`
}

type eventSummary struct {
	Total     int            `json:"total"`
	Attacker  int            `json:"attacker"`
	ByType    map[string]int `json:"by_type"`
	FirstAt   *time.Time     `json:"first_at,omitempty"`
	LastAt    *time.Time     `json:"last_at,omitempty"`
	Truncated bool           `json:"truncated"`
}

type afterActionReport struct {
	Run      reportSummary      `json:"run"`
	Score    *scoreView         `json:"score,omitempty"`
	Coverage *coverage.Report   `json:"coverage,omitempty"`
	Events   *eventSummary      `json:"events,omitempty"`
	Sessions []terminal.Summary `json:"sessions,omitempty"`
}

func (s *Server) handleRunReport(w http.ResponseWriter, r *http.Request) {
	run, sc, ok := s.scoreRun(w, r)
	if !ok {
		return
	}

	rep := afterActionReport{Run: reportSummary{
		Scenario: sc.Slug, Name: sc.Name, Difficulty: sc.Difficulty, Category: sc.Category,
		Status: string(run.Status), CreatedAt: run.CreatedAt, StartedAt: run.StartedAt, EndedAt: run.EndedAt,
	}}
	if run.TeamID != uuid.Nil {
		rep.Run.TeamID = run.TeamID.String()
	}
	if run.StartedAt != nil {
		end := time.Now().UTC()
		if run.EndedAt != nil {
			end = *run.EndedAt
		}
		if d := end.Sub(*run.StartedAt); d > 0 {
			rep.Run.DurationS = int64(d.Seconds())
		}
	}

	// Score (Plan 20).
	if s.opts.Scoring != nil {
		view, err := s.score(r.Context(), run, sc)
		if err != nil {
			s.internalError(w, err)
			return
		}
		rep.Score = &view
	}

	// Range events, used for both the activity summary (Plan 18) and the coverage report (Plan 22).
	var events []telemetry.Event
	if s.opts.Telemetry != nil && s.opts.Telemetry.Querier != nil {
		evs, err := s.opts.Telemetry.Querier.Query(r.Context(), telemetry.Filter{RunID: run.ID, Limit: telemetry.DefaultLimit})
		if err != nil {
			s.internalError(w, err)
			return
		}
		events = evs
		rep.Events = summarizeEvents(events)
	}
	if s.opts.Coverage != nil {
		cov := events
		if s.opts.Coverage.Events != nil && (s.opts.Telemetry == nil || s.opts.Telemetry.Querier == nil) {
			evs, err := s.opts.Coverage.Events.Query(r.Context(), telemetry.Filter{RunID: run.ID, Limit: telemetry.DefaultLimit})
			if err != nil {
				s.internalError(w, err)
				return
			}
			cov = evs
		}
		c := coverage.Compute(sc.MitreTechniques, cov, s.opts.Coverage.Catalogue)
		rep.Coverage = &c
	}

	// Recorded sessions (Plan 25), newest first.
	if s.opts.Terminal != nil && s.opts.Terminal.Audit != nil {
		sessions, err := s.opts.Terminal.Audit.List(run.ID)
		if err != nil {
			s.internalError(w, err)
			return
		}
		sort.SliceStable(sessions, func(i, j int) bool { return sessions[i].StartedAt.After(sessions[j].StartedAt) })
		rep.Sessions = sessions
	}

	writeJSON(w, http.StatusOK, rep)
}

// summarizeEvents counts range events by type and attacker role and finds the activity window.
func summarizeEvents(events []telemetry.Event) *eventSummary {
	sum := &eventSummary{ByType: map[string]int{}, Total: len(events), Truncated: len(events) >= telemetry.DefaultLimit}
	for i := range events {
		e := events[i]
		sum.ByType[e.EventType]++
		if e.IsAttacker {
			sum.Attacker++
		}
		if sum.FirstAt == nil || e.TS.Before(*sum.FirstAt) {
			at := e.TS
			sum.FirstAt = &at
		}
		if sum.LastAt == nil || e.TS.After(*sum.LastAt) {
			at := e.TS
			sum.LastAt = &at
		}
	}
	return sum
}
