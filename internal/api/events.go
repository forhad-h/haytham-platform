package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

// Telemetry wires the range event pipeline (Plan 18) into the API: a write Sink for collectors and the
// adversary engine, a Querier the dashboard reads, and an optional host Collector. The zero value (nil
// option) leaves the event endpoints unregistered.
type Telemetry struct {
	Sink      telemetry.Sink
	Querier   telemetry.Querier
	Collector *telemetry.HostCollector
}

func (s *Server) registerEvents() {
	if s.opts.Telemetry == nil {
		return
	}
	s.mux.HandleFunc("GET /v1/runs/{id}/events", s.authenticated(s.handleListEvents))
	s.mux.HandleFunc("POST /v1/runs/{id}/collect", s.instructor(s.handleCollect))
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	id, ok := parseID(w, r)
	if !ok {
		return
	}
	run, err := s.runs.Get(r.Context(), id)
	if err == nil && !principalFrom(r.Context()).CanSeeTeam(run.TeamID) {
		writeError(w, http.StatusNotFound, "run not found")
		return
	}
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeError(w, http.StatusNotFound, "run not found")
		} else {
			s.internalError(w, err)
		}
		return
	}
	q := r.URL.Query()
	f := telemetry.Filter{RunID: id, Host: q.Get("host"), EventType: q.Get("type")}
	switch q.Get("attacker") {
	case "true":
		t := true
		f.Attacker = &t
	case "false":
		t := false
		f.Attacker = &t
	}
	if v := q.Get("since"); v != "" {
		if ts, err := time.Parse(time.RFC3339, v); err == nil {
			f.Since = ts
		}
	}
	if v := q.Get("limit"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			f.Limit = n
		}
	}
	events, err := s.opts.Telemetry.Querier.Query(r.Context(), f)
	if err != nil {
		s.internalError(w, err)
		return
	}
	if events == nil {
		events = []telemetry.Event{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": events})
}

func (s *Server) handleCollect(w http.ResponseWriter, r *http.Request) {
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
	col := s.opts.Telemetry.Collector
	if col == nil {
		writeError(w, http.StatusNotImplemented, "host collection is not configured")
		return
	}
	var sc scenario.Scenario
	for _, c := range s.runs.Scenarios() {
		if c.Slug == run.ScenarioSlug {
			sc = c
		}
	}
	var req struct {
		Hosts []string `json:"hosts"`
	}
	_ = json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req)
	hosts := req.Hosts
	if len(hosts) == 0 {
		hosts = collectableHosts(sc)
	}
	collected := map[string]int{}
	for _, h := range hosts {
		if !slices.Contains(collectableHosts(sc), h) {
			writeError(w, http.StatusBadRequest, "host "+h+" cannot be collected from")
			return
		}
		n, err := col.Snapshot(r.Context(), s.opts.Telemetry.Sink, run.ID, run.Namespace, h, isAttackerHost(h))
		if err != nil {
			s.log.Error("telemetry snapshot failed", "host", h, "err", err)
			writeError(w, http.StatusBadGateway, "could not collect from "+h+": "+err.Error())
			return
		}
		collected[h] = n
	}
	writeJSON(w, http.StatusOK, map[string]any{"collected": collected})
}

// collectableHosts are the container hosts a snapshot can exec into: the scenario's non-VM hosts and
// the attacker box. VM hosts, Caldera and traffic generators are excluded (same rule as atomics).
func collectableHosts(sc scenario.Scenario) []string {
	hosts := []string{rangeprov.AttackerHost}
	for _, h := range sc.Hosts {
		if !h.IsVM() {
			hosts = append(hosts, h.Name)
		}
	}
	slices.Sort(hosts)
	return hosts
}

// isAttackerHost reports whether a host is the adversary's box, which tags its events is_attacker.
func isAttackerHost(host string) bool { return host == rangeprov.AttackerHost }

// recordEvents emits events on the configured sink, logging but not failing the request on error.
func (s *Server) recordEvents(ctx context.Context, events ...telemetry.Event) {
	if s.opts.Telemetry == nil || s.opts.Telemetry.Sink == nil {
		return
	}
	if err := s.opts.Telemetry.Sink.Emit(ctx, events...); err != nil {
		s.log.Warn("telemetry emit failed", "err", err)
	}
}

// recordAtomic records an atomic test run as a range event.
func (s *Server) recordAtomic(ctx context.Context, runID uuid.UUID, host, atomicID, technique string, succeeded, cleanedUp bool, exitCode int) {
	s.recordEvents(ctx, telemetry.AtomicEvent(runID, host, atomicID, technique, isAttackerHost(host), succeeded, cleanedUp, exitCode))
}
