// Package telemetry collects range events (process executions, network connections, adversary
// actions) into an event store, so detection and scoring (Phase 4) have a stream to work against.
//
// Collectors write to a Sink. Haytham ships a minimal pipeline — a PostgreSQL event store and an
// in-memory ring buffer — behind that interface, so a deployment can tee events to al-Idrisi's Kafka
// ingestion or Ibn Majid's streaming without changing the collectors. Events carry is_attacker so the
// blue-team view can separate adversary behaviour from the noise.
package telemetry

import (
	"context"
	"encoding/json"
	"sort"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Source types (events.source_type).
const (
	SourceHost       = "host"
	SourceNetwork    = "network"
	SourceDetection  = "detection"
	SourceUserAction = "user_action"
)

// Event types (events.event_type).
const (
	TypeProcessExec = "process_exec"
	TypeNetworkConn = "network_conn"
	TypeFileWrite   = "file_write"
	TypeListen      = "listen"
	TypeAtomicRun   = "atomic_run"
	TypePlaybookRun = "playbook_run"
	TypeEmulation   = "emulation"
	TypeFlagCapture = "flag_capture"
)

// Event is one telemetry record from a range (the events row of README section 8). Payload is free-form
// JSON specific to the event type.
type Event struct {
	ID             uuid.UUID       `json:"id"`
	RunID          uuid.UUID       `json:"run_id"`
	TS             time.Time       `json:"ts"`
	SourceType     string          `json:"source_type"`
	SourceID       string          `json:"source_id,omitempty"`
	EventType      string          `json:"event_type"`
	Severity       string          `json:"severity,omitempty"`
	MitreTechnique string          `json:"mitre_technique,omitempty"`
	Payload        json.RawMessage `json:"payload,omitempty"`
	IsAttacker     bool            `json:"is_attacker"`
	IsDetected     bool            `json:"is_detected"`
}

// payload marshals v into an Event's Payload, falling back to an empty object.
func payload(v any) json.RawMessage {
	if v == nil {
		return json.RawMessage(`{}`)
	}
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return b
}

// Filter narrows a Query. The zero value matches every event of the run.
type Filter struct {
	RunID     uuid.UUID
	Host      string    // source_id, exact
	EventType string    // event_type, exact
	Attacker  *bool     // nil: either; else match is_attacker
	Since     time.Time // events at or after this time
	Limit     int       // newest first; <= 0 means DefaultLimit
}

// DefaultLimit caps a Query that asks for none.
const DefaultLimit = 500

func (f Filter) limit() int {
	if f.Limit <= 0 || f.Limit > DefaultLimit {
		return DefaultLimit
	}
	return f.Limit
}

func (f Filter) match(e Event) bool {
	switch {
	case f.RunID != uuid.Nil && e.RunID != f.RunID:
		return false
	case f.Host != "" && e.SourceID != f.Host:
		return false
	case f.EventType != "" && e.EventType != f.EventType:
		return false
	case f.Attacker != nil && e.IsAttacker != *f.Attacker:
		return false
	case !f.Since.IsZero() && e.TS.Before(f.Since):
		return false
	}
	return true
}

// Sink is the write side of the pipeline: collectors call Emit. Implementations must be safe for
// concurrent use.
type Sink interface {
	Emit(ctx context.Context, events ...Event) error
}

// Querier is the read side: the API lists a run's events, newest first.
type Querier interface {
	Query(ctx context.Context, f Filter) ([]Event, error)
}

// prepare stamps an event with an ID and timestamp if they are unset.
func prepare(e Event) Event {
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	if e.TS.IsZero() {
		e.TS = time.Now().UTC()
	}
	if len(e.Payload) == 0 {
		e.Payload = json.RawMessage(`{}`)
	}
	return e
}

// Tee fans every event out to each sink; the first error is returned after trying them all.
func Tee(sinks ...Sink) Sink { return teeSink(sinks) }

type teeSink []Sink

func (t teeSink) Emit(ctx context.Context, events ...Event) error {
	var first error
	for _, s := range t {
		if err := s.Emit(ctx, events...); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Discard is a Sink that drops every event.
var Discard Sink = discard{}

type discard struct{}

func (discard) Emit(context.Context, ...Event) error { return nil }

// MemorySink keeps the most recent events in a ring buffer. It is the development/no-database store and
// satisfies both Sink and Querier, so the dashboard and tests work without PostgreSQL.
type MemorySink struct {
	mu   sync.Mutex
	cap  int
	ring []Event
}

// NewMemorySink returns a MemorySink holding up to capacity events (DefaultLimit*2 when <= 0).
func NewMemorySink(capacity int) *MemorySink {
	if capacity <= 0 {
		capacity = DefaultLimit * 2
	}
	return &MemorySink{cap: capacity}
}

// Emit implements Sink.
func (m *MemorySink) Emit(_ context.Context, events ...Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range events {
		m.ring = append(m.ring, prepare(e))
	}
	if over := len(m.ring) - m.cap; over > 0 {
		m.ring = append(m.ring[:0], m.ring[over:]...)
	}
	return nil
}

// Query implements Querier, newest first.
func (m *MemorySink) Query(_ context.Context, f Filter) ([]Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Event, 0, len(m.ring))
	for _, e := range m.ring {
		if f.match(e) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].TS.After(out[j].TS) })
	if len(out) > f.limit() {
		out = out[:f.limit()]
	}
	return out, nil
}
