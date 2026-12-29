package api

import (
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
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

	// ?format=md returns a Markdown document an instructor can save or share without the browser's print.
	if r.URL.Query().Get("format") == "md" {
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="after-action-`+sc.Slug+`.md"`)
		_, _ = io.WriteString(w, rep.markdown())
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

// markdown renders the report as a standalone Markdown document.
func (rep afterActionReport) markdown() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# After-action report: %s\n\n", rep.Run.Name)
	fmt.Fprintf(&b, "- **Scenario:** %s\n- **Difficulty:** %s\n- **Category:** %s\n- **Status:** %s\n",
		rep.Run.Scenario, rep.Run.Difficulty, rep.Run.Category, rep.Run.Status)
	if rep.Run.DurationS > 0 {
		fmt.Fprintf(&b, "- **Duration:** %dm %ds\n", rep.Run.DurationS/60, rep.Run.DurationS%60)
	}

	if rep.Score != nil {
		fmt.Fprintf(&b, "\n## Score: %d\n\n", rep.Score.Score)
		var done int
		for _, o := range rep.Score.Objectives {
			if o.Completed {
				done++
			}
		}
		fmt.Fprintf(&b, "Flags captured: %d / %d\n\n", done, rep.Score.FlagsTotal)
		if len(rep.Score.Components) > 0 {
			b.WriteString("| Component | Earned | Max |\n|---|---:|---:|\n")
			for _, c := range rep.Score.Components {
				fmt.Fprintf(&b, "| %s | %d | %d |\n", c.Description, c.EarnedPoints, c.MaxPoints)
			}
		}
	}

	if rep.Coverage != nil {
		fmt.Fprintf(&b, "\n## ATT&CK coverage\n\n%d of %d planned techniques executed.\n",
			rep.Coverage.Executed, rep.Coverage.Planned)
	}

	if rep.Events != nil {
		plus := ""
		if rep.Events.Truncated {
			plus = "+"
		}
		fmt.Fprintf(&b, "\n## Activity\n\n%d%s events, %d from attackers.\n\n", rep.Events.Total, plus, rep.Events.Attacker)
		if len(rep.Events.ByType) > 0 {
			types := make([]string, 0, len(rep.Events.ByType))
			for k := range rep.Events.ByType {
				types = append(types, k)
			}
			sort.Strings(types)
			b.WriteString("| Event type | Count |\n|---|---:|\n")
			for _, k := range types {
				fmt.Fprintf(&b, "| %s | %d |\n", k, rep.Events.ByType[k])
			}
		}
	}

	if len(rep.Sessions) > 0 {
		fmt.Fprintf(&b, "\n## Recorded sessions (%d)\n\n", len(rep.Sessions))
		for _, sv := range rep.Sessions {
			fmt.Fprintf(&b, "- %s (%s) — %s\n", sv.User, sv.Role, sv.StartedAt.Format(time.RFC3339))
		}
	}
	return b.String()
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
