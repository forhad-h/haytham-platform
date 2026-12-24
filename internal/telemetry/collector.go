package telemetry

import (
	"bufio"
	"context"
	"strings"

	"github.com/google/uuid"
)

// Execer runs a command in a range host's container and resolves a host's running pod. *emulation.Kube
// satisfies it (the same exec path the terminal, atomics and Caldera use).
type Execer interface {
	Exec(ctx context.Context, ns, pod, container string, cmd []string, stdin []byte) (stdout, stderr []byte, err error)
	RunningPod(ctx context.Context, ns, host string) (string, error)
}

// HostCollector gathers host telemetry from a range container over the exec API. Targets carry only a
// shell, so it reads what POSIX utilities and /proc expose: running processes and listening sockets. No
// agent is installed and the range needs no internet.
type HostCollector struct {
	Exec Execer
	// MaxProcesses caps process events per snapshot (DefaultMaxProcesses when <= 0).
	MaxProcesses int
}

// DefaultMaxProcesses limits one snapshot so a busy host cannot flood the store.
const DefaultMaxProcesses = 200

// snapshotScript lists "pid\tcommand" for each process (ps, then a /proc fallback) and then listening
// TCP sockets prefixed with "LISTEN\t" (ss, then netstat), all through one /bin/sh invocation.
const snapshotScript = `
if command -v ps >/dev/null 2>&1; then
  ps -e -o pid= -o args= 2>/dev/null | sed 's/^[[:space:]]*//; s/[[:space:]]\{1,\}/\t/'
else
  for d in /proc/[0-9]*; do
    pid=${d#/proc/}
    comm=$(cat "$d/comm" 2>/dev/null) || continue
    printf '%s\t%s\n' "$pid" "$comm"
  done
fi
if command -v ss >/dev/null 2>&1; then
  ss -ltn 2>/dev/null | awk 'NR>1 {print "LISTEN\t" $4}'
elif command -v netstat >/dev/null 2>&1; then
  netstat -ltn 2>/dev/null | awk '/^tcp/ {print "LISTEN\t" $4}'
fi
`

// Snapshot execs once into host and emits its processes and listening sockets to sink. isAttacker tags
// every event (the adversary engine decides which hosts are the attacker). It returns the number of
// events emitted.
func (c *HostCollector) Snapshot(ctx context.Context, sink Sink, runID uuid.UUID, ns, host string, isAttacker bool) (int, error) {
	pod, err := c.Exec.RunningPod(ctx, ns, host)
	if err != nil {
		return 0, err
	}
	stdout, _, err := c.Exec.Exec(ctx, ns, pod, host, []string{"/bin/sh", "-c", snapshotScript}, nil)
	if err != nil {
		return 0, err
	}
	max := c.MaxProcesses
	if max <= 0 {
		max = DefaultMaxProcesses
	}

	var events []Event
	base := Event{RunID: runID, SourceType: SourceHost, SourceID: host, IsAttacker: isAttacker}
	procs := 0
	sc := bufio.NewScanner(strings.NewReader(string(stdout)))
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		if line == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "LISTEN\t"); ok {
			addr := strings.TrimSpace(rest)
			e := base
			e.SourceType = SourceNetwork
			e.EventType = TypeListen
			e.Payload = payload(map[string]string{"local": addr})
			events = append(events, e)
			continue
		}
		if procs >= max {
			continue
		}
		pid, cmd, _ := strings.Cut(line, "\t")
		cmd = strings.TrimSpace(cmd)
		if cmd == "" {
			continue
		}
		e := base
		e.EventType = TypeProcessExec
		e.Payload = payload(map[string]string{"pid": strings.TrimSpace(pid), "command": cmd})
		events = append(events, e)
		procs++
	}
	if err := sc.Err(); err != nil {
		return 0, err
	}
	if len(events) == 0 {
		return 0, nil
	}
	if err := sink.Emit(ctx, events...); err != nil {
		return 0, err
	}
	return len(events), nil
}

// AtomicEvent is the record of an Atomic Red Team-style technique test (Plan 16) having run in a host.
func AtomicEvent(runID uuid.UUID, host, atomicID, technique string, isAttacker, succeeded, cleanedUp bool, exitCode int) Event {
	sev := "info"
	if succeeded {
		sev = "high"
	}
	return Event{
		RunID: runID, SourceType: SourceUserAction, SourceID: host, EventType: TypeAtomicRun,
		Severity: sev, MitreTechnique: technique, IsAttacker: isAttacker,
		Payload: payload(map[string]any{"atomic": atomicID, "succeeded": succeeded, "cleaned_up": cleanedUp, "exit_code": exitCode}),
	}
}

// FlagCaptureEvent records a trainee capturing a flag that proves an objective (Plan 20 scoring).
func FlagCaptureEvent(runID uuid.UUID, objectiveID, flagID string) Event {
	return Event{
		RunID: runID, SourceType: SourceUserAction, SourceID: "trainee", EventType: TypeFlagCapture,
		Severity: "info",
		Payload:  payload(map[string]any{"objective": objectiveID, "flag": flagID}),
	}
}

// PlaybookEvent is the record of an attack playbook (Plan 17) having run against a range.
func PlaybookEvent(runID uuid.UUID, playbookID string, isAttacker, completed bool, steps int) Event {
	return Event{
		RunID: runID, SourceType: SourceUserAction, SourceID: AttackerLabel, EventType: TypePlaybookRun,
		Severity: "high", IsAttacker: isAttacker,
		Payload: payload(map[string]any{"playbook": playbookID, "completed": completed, "steps": steps}),
	}
}

// AttackerLabel is the source_id used for events that come from the adversary engine rather than one
// named host.
const AttackerLabel = "adversary"
