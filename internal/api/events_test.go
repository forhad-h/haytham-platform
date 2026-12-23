package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
	"github.com/forhad-h/haytham-platform/internal/telemetry"
)

type fakeTelemetryExec struct{ stdout string }

func (fakeTelemetryExec) RunningPod(context.Context, string, string) (string, error) {
	return "pod-1", nil
}
func (f fakeTelemetryExec) Exec(context.Context, string, string, string, []string, []byte) ([]byte, []byte, error) {
	return []byte(f.stdout), nil, nil
}

func eventsServer(t *testing.T) (http.Handler, *store.Memory, *telemetry.MemorySink, string) {
	t.Helper()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	sc := storetest.Scenario()
	sc.MitreTechniques = []string{"T1082"}
	st := store.NewMemory()
	m, err := orchestrator.New(context.Background(), st, readyRanges{}, scenario.Catalog{sc.Slug: sc}, log)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	cat, err := atomics.Load()
	if err != nil {
		t.Fatal(err)
	}
	sink := telemetry.NewMemorySink(0)
	col := &telemetry.HostCollector{Exec: fakeTelemetryExec{stdout: "1\tinit\n42\thttpd\nLISTEN\t0.0.0.0:80\n"}}
	srv := New(log, m, st, Options{
		Atomics:   &AtomicService{Catalogue: cat, AtomicRunner: &fakeAtomicRunner{}},
		Telemetry: &Telemetry{Sink: sink, Querier: sink, Collector: col},
	})
	team := newTeam(t, st)
	_, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": sc.Slug, "team_id": team})
	m.Wait()
	return srv, st, sink, body["id"].(string)
}

func TestCollectAndListEvents(t *testing.T) {
	srv, _, _, run := eventsServer(t)

	// Collecting from all hosts snapshots the web host and the attacker box.
	rec, body := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/collect", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("collect = %d %v", rec.Code, body)
	}
	collected, _ := body["collected"].(map[string]any)
	if len(collected) != 2 {
		t.Fatalf("collected from %v, want web and attacker", collected)
	}

	rec, body = do(t, srv, http.MethodGet, "/v1/runs/"+run+"/events", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("events = %d %v", rec.Code, body)
	}
	events, _ := body["events"].([]any)
	if len(events) != 6 { // 3 per host (2 processes + 1 listen) x 2 hosts
		t.Fatalf("got %d events, want 6", len(events))
	}

	// Attacker-box events are tagged; the web host's are not.
	_, body = do(t, srv, http.MethodGet, "/v1/runs/"+run+"/events?attacker=true", nil)
	atk, _ := body["events"].([]any)
	if len(atk) != 3 {
		t.Fatalf("attacker events = %d, want 3", len(atk))
	}
	for _, e := range atk {
		if e.(map[string]any)["source_id"] != "attacker" {
			t.Fatalf("attacker filter returned %v", e)
		}
	}

	// Filter by event type.
	_, body = do(t, srv, http.MethodGet, "/v1/runs/"+run+"/events?type=listen", nil)
	if listens, _ := body["events"].([]any); len(listens) != 2 {
		t.Fatalf("listen events = %d, want 2", len(listens))
	}
}

func TestAtomicRunEmitsEvent(t *testing.T) {
	srv, _, _, run := eventsServer(t)

	rec, _ := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/atomics",
		map[string]any{"host": "attacker", "atomic": "t1082-system-info"})
	if rec.Code != http.StatusOK {
		t.Fatalf("run atomic = %d", rec.Code)
	}

	_, body := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/events?type=atomic_run", nil)
	events, _ := body["events"].([]any)
	if len(events) != 1 {
		t.Fatalf("atomic_run events = %d, want 1", len(events))
	}
	e := events[0].(map[string]any)
	if e["mitre_technique"] == "" || e["is_attacker"] != true || e["source_id"] != "attacker" {
		t.Fatalf("atomic event not tagged from the adversary engine: %v", e)
	}
}

func TestCollectRejectsUnknownHost(t *testing.T) {
	srv, _, _, run := eventsServer(t)
	rec, body := do(t, srv, http.MethodPost, "/v1/runs/"+run+"/collect", map[string]any{"hosts": []string{"nope"}})
	if rec.Code != http.StatusBadRequest || !strings.Contains(body["error"].(string), "nope") {
		t.Fatalf("expected 400 for unknown host, got %d %v", rec.Code, body)
	}
}

func TestEventsEndpointsOffWhenUnconfigured(t *testing.T) {
	srv, _, slug := newServer(t)
	_, body := do(t, srv, http.MethodPost, "/v1/runs", map[string]any{"scenario": slug, "team_id": teamA})
	run := body["id"].(string)
	rec, _ := do(t, srv, http.MethodGet, "/v1/runs/"+run+"/events", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("events endpoint should be absent without Telemetry, got %d", rec.Code)
	}
}
