package telemetry

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// fakeExec returns canned command output, standing in for the Kubernetes exec API.
type fakeExec struct {
	stdout string
	err    error
	gotCmd []string
}

func (f *fakeExec) RunningPod(context.Context, string, string) (string, error) { return "pod-1", nil }

func (f *fakeExec) Exec(_ context.Context, _, _, _ string, cmd []string, _ []byte) ([]byte, []byte, error) {
	f.gotCmd = cmd
	return []byte(f.stdout), nil, f.err
}

func TestHostCollectorSnapshot(t *testing.T) {
	ctx := context.Background()
	fx := &fakeExec{stdout: strings.Join([]string{
		"1\t/sbin/init",
		"42\tapache2 -DFOREGROUND",
		"LISTEN\t0.0.0.0:80",
		"", // blank line is skipped
	}, "\n")}
	col := &HostCollector{Exec: fx}
	m := NewMemorySink(0)
	run := uuid.New()

	n, err := col.Snapshot(ctx, m, run, "range-ns", "dvwa", false)
	if err != nil {
		t.Fatal(err)
	}
	if n != 3 {
		t.Fatalf("emitted %d events, want 3", n)
	}

	procs, _ := m.Query(ctx, Filter{RunID: run, EventType: TypeProcessExec})
	if len(procs) != 2 {
		t.Fatalf("process events: got %d, want 2", len(procs))
	}
	var p map[string]string
	if err := json.Unmarshal(procs[0].Payload, &p); err != nil {
		t.Fatal(err)
	}
	if p["command"] == "" || p["pid"] == "" {
		t.Fatalf("process payload incomplete: %v", p)
	}

	listens, _ := m.Query(ctx, Filter{RunID: run, EventType: TypeListen})
	if len(listens) != 1 || listens[0].SourceType != SourceNetwork {
		t.Fatalf("listen events: %+v", listens)
	}
}

func TestHostCollectorTagsAttacker(t *testing.T) {
	ctx := context.Background()
	fx := &fakeExec{stdout: "7\tnc -l 4444\n"}
	col := &HostCollector{Exec: fx}
	m := NewMemorySink(0)
	run := uuid.New()
	if _, err := col.Snapshot(ctx, m, run, "ns", "attacker", true); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Query(ctx, Filter{RunID: run})
	if len(got) != 1 || !got[0].IsAttacker {
		t.Fatalf("attacker snapshot not tagged: %+v", got)
	}
}

func TestHostCollectorCapsProcesses(t *testing.T) {
	ctx := context.Background()
	var b strings.Builder
	for i := 0; i < 10; i++ {
		b.WriteString("1\tproc\n")
	}
	col := &HostCollector{Exec: &fakeExec{stdout: b.String()}, MaxProcesses: 4}
	m := NewMemorySink(0)
	run := uuid.New()
	n, err := col.Snapshot(ctx, m, run, "ns", "dvwa", false)
	if err != nil {
		t.Fatal(err)
	}
	if n != 4 {
		t.Fatalf("cap not applied: emitted %d, want 4", n)
	}
}
