package telemetry

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestMemorySinkEmitAndQuery(t *testing.T) {
	ctx := context.Background()
	m := NewMemorySink(0)
	run := uuid.New()
	other := uuid.New()

	mustEmit(t, m, ctx,
		Event{RunID: run, SourceType: SourceHost, SourceID: "dvwa", EventType: TypeProcessExec},
		Event{RunID: run, SourceType: SourceHost, SourceID: "attacker", EventType: TypeProcessExec, IsAttacker: true},
		Event{RunID: run, SourceType: SourceNetwork, SourceID: "dvwa", EventType: TypeListen},
		Event{RunID: other, SourceType: SourceHost, SourceID: "dvwa", EventType: TypeProcessExec},
	)

	all, err := m.Query(ctx, Filter{RunID: run})
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("run filter: got %d events, want 3", len(all))
	}
	for _, e := range all {
		if e.ID == uuid.Nil || e.TS.IsZero() || len(e.Payload) == 0 {
			t.Fatalf("event not stamped: %+v", e)
		}
	}

	byType, _ := m.Query(ctx, Filter{RunID: run, EventType: TypeListen})
	if len(byType) != 1 || byType[0].EventType != TypeListen {
		t.Fatalf("type filter: %+v", byType)
	}

	attacker := true
	atk, _ := m.Query(ctx, Filter{RunID: run, Attacker: &attacker})
	if len(atk) != 1 || atk[0].SourceID != "attacker" {
		t.Fatalf("attacker filter: %+v", atk)
	}

	host, _ := m.Query(ctx, Filter{RunID: run, Host: "dvwa"})
	if len(host) != 2 {
		t.Fatalf("host filter: got %d, want 2", len(host))
	}
}

func TestMemorySinkNewestFirstAndLimit(t *testing.T) {
	ctx := context.Background()
	m := NewMemorySink(0)
	run := uuid.New()
	base := time.Now().UTC()
	for i := 0; i < 5; i++ {
		mustEmit(t, m, ctx, Event{RunID: run, SourceType: SourceHost, EventType: TypeProcessExec, TS: base.Add(time.Duration(i) * time.Second)})
	}
	got, _ := m.Query(ctx, Filter{RunID: run, Limit: 3})
	if len(got) != 3 {
		t.Fatalf("limit: got %d, want 3", len(got))
	}
	if !got[0].TS.After(got[1].TS) || !got[1].TS.After(got[2].TS) {
		t.Fatal("events not newest-first")
	}
}

func TestMemorySinkRingEviction(t *testing.T) {
	ctx := context.Background()
	m := NewMemorySink(2)
	run := uuid.New()
	for i := 0; i < 5; i++ {
		mustEmit(t, m, ctx, Event{RunID: run, SourceType: SourceHost, EventType: TypeProcessExec})
	}
	got, _ := m.Query(ctx, Filter{RunID: run})
	if len(got) != 2 {
		t.Fatalf("ring keeps %d, want 2", len(got))
	}
}

func TestSinceFilter(t *testing.T) {
	ctx := context.Background()
	m := NewMemorySink(0)
	run := uuid.New()
	old := time.Now().Add(-time.Hour).UTC()
	recent := time.Now().UTC()
	mustEmit(t, m, ctx,
		Event{RunID: run, SourceType: SourceHost, EventType: TypeProcessExec, TS: old},
		Event{RunID: run, SourceType: SourceHost, EventType: TypeProcessExec, TS: recent},
	)
	got, _ := m.Query(ctx, Filter{RunID: run, Since: recent.Add(-time.Minute)})
	if len(got) != 1 {
		t.Fatalf("since filter: got %d, want 1", len(got))
	}
}

func TestTeeFansOut(t *testing.T) {
	ctx := context.Background()
	a, b := NewMemorySink(0), NewMemorySink(0)
	run := uuid.New()
	if err := Tee(a, b).Emit(ctx, Event{RunID: run, SourceType: SourceHost, EventType: TypeProcessExec}); err != nil {
		t.Fatal(err)
	}
	ga, _ := a.Query(ctx, Filter{RunID: run})
	gb, _ := b.Query(ctx, Filter{RunID: run})
	if len(ga) != 1 || len(gb) != 1 {
		t.Fatalf("tee did not reach both sinks: %d, %d", len(ga), len(gb))
	}
}

func TestAtomicEventTagging(t *testing.T) {
	run := uuid.New()
	e := AtomicEvent(run, "attacker", "t1082-system-info", "T1082", true, true, false, 0)
	if !e.IsAttacker || e.MitreTechnique != "T1082" || e.EventType != TypeAtomicRun {
		t.Fatalf("attacker atomic event wrong: %+v", e)
	}
	h := AtomicEvent(run, "dvwa", "t1082-system-info", "T1082", false, true, true, 0)
	if h.IsAttacker {
		t.Fatal("non-attacker host should not be tagged is_attacker")
	}
}

func mustEmit(t *testing.T, s Sink, ctx context.Context, events ...Event) {
	t.Helper()
	if err := s.Emit(ctx, events...); err != nil {
		t.Fatal(err)
	}
}
