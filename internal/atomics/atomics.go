// Package atomics runs small, ATT&CK-aligned adversary tests (inspired by Atomic Red Team) inside a
// range host, so detection and scoring exercises have real technique executions to find. The catalogue
// is embedded (spec/atomics.v1.json); tests are chosen by technique, and run through the Kubernetes exec
// API, so no tooling has to be installed in the target and the range needs no internet.
package atomics

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/forhad-h/haytham-platform/spec"
)

var techniqueID = regexp.MustCompile(`^T[0-9]{4}(\.[0-9]{3})?$`)

// Technique is an ATT&CK technique the catalogue covers.
type Technique struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Tactic string `json:"tactic"`
}

// Atomic is one test: a shell command that produces an observable technique execution.
type Atomic struct {
	ID          string `json:"id"`
	Technique   string `json:"technique"`
	Name        string `json:"name"`
	Description string `json:"description"`
	// Command is the POSIX shell run in the target host.
	Command string `json:"command"`
	// Check, when set, is a shell test run after Command; a zero exit means the effect is present.
	Check string `json:"check,omitempty"`
	// Cleanup, when set, is run to undo the test's effect.
	Cleanup string `json:"cleanup,omitempty"`
	// ElevationRequired marks tests that need root.
	ElevationRequired bool `json:"elevationRequired,omitempty"`
	// ExpectFailure marks tests whose command is meant to fail (for example a blocked download), so a
	// non-zero exit still counts as the test having run successfully.
	ExpectFailure bool `json:"expectFailure,omitempty"`
}

// Catalogue is the set of techniques and atomics the orchestrator knows.
type Catalogue struct {
	Version    string      `json:"version"`
	Techniques []Technique `json:"techniques"`
	Atomics    []Atomic    `json:"atomics"`
}

// Load parses and validates the embedded catalogue.
func Load() (*Catalogue, error) {
	var c Catalogue
	if err := json.Unmarshal(spec.AtomicsV1, &c); err != nil {
		return nil, fmt.Errorf("atomics catalogue: %w", err)
	}
	if err := c.validate(); err != nil {
		return nil, err
	}
	return &c, nil
}

func (c *Catalogue) validate() error {
	techniques := map[string]bool{}
	for _, t := range c.Techniques {
		if !techniqueID.MatchString(t.ID) {
			return fmt.Errorf("technique %q is not an ATT&CK technique ID", t.ID)
		}
		if t.Name == "" || t.Tactic == "" {
			return fmt.Errorf("technique %s is missing a name or tactic", t.ID)
		}
		techniques[t.ID] = true
	}
	ids := map[string]bool{}
	for _, a := range c.Atomics {
		if a.ID == "" || a.Name == "" || a.Command == "" {
			return fmt.Errorf("atomic %q is missing id, name or command", a.ID)
		}
		if ids[a.ID] {
			return fmt.Errorf("duplicate atomic id %q", a.ID)
		}
		ids[a.ID] = true
		if !techniques[a.Technique] {
			return fmt.Errorf("atomic %s references unknown technique %q", a.ID, a.Technique)
		}
	}
	if len(c.Atomics) == 0 {
		return fmt.Errorf("catalogue has no atomics")
	}
	return nil
}

// Atomic returns the atomic with the given id.
func (c *Catalogue) Atomic(id string) (Atomic, bool) {
	i := slices.IndexFunc(c.Atomics, func(a Atomic) bool { return a.ID == id })
	if i < 0 {
		return Atomic{}, false
	}
	return c.Atomics[i], true
}

// ForTechniques returns the atomics whose technique is in the given list (a scenario's mitreTechniques).
// A scenario technique with a sub-technique (T1059.004) also matches the parent (T1059) and the reverse.
func (c *Catalogue) ForTechniques(techniques []string) []Atomic {
	want := map[string]bool{}
	for _, t := range techniques {
		want[t] = true
		if base, _, found := strings.Cut(t, "."); found {
			want[base] = true
		}
	}
	var out []Atomic
	for _, a := range c.Atomics {
		base, _, _ := strings.Cut(a.Technique, ".")
		if want[a.Technique] || want[base] {
			out = append(out, a)
		}
	}
	return out
}

// Execer runs a command in a range host's container. *emulation.Kube satisfies it.
type Execer interface {
	Exec(ctx context.Context, ns, pod, container string, cmd []string, stdin []byte) (stdout, stderr []byte, err error)
	RunningPod(ctx context.Context, ns, host string) (string, error)
}

// Runner executes atomics in range hosts.
type Runner struct {
	Exec      Execer
	Catalogue *Catalogue
}

// Result is the outcome of running one atomic.
type Result struct {
	Atomic    string        `json:"atomic"`
	Technique string        `json:"technique"`
	Host      string        `json:"host"`
	ExitCode  int           `json:"exit_code"`
	Output    string        `json:"output"`
	Checked   bool          `json:"checked"`
	Succeeded bool          `json:"succeeded"`
	CleanedUp bool          `json:"cleaned_up,omitempty"`
	Duration  time.Duration `json:"duration_ns"`
}

// Run executes atomic atomicID in host and reports what happened. A test with a Check succeeds when the
// check passes; otherwise it succeeds when the command exits zero (or non-zero for an ExpectFailure
// test). Cleanup, when present, always runs.
func (r *Runner) Run(ctx context.Context, ns, host, atomicID string) (Result, error) {
	a, ok := r.Catalogue.Atomic(atomicID)
	if !ok {
		return Result{}, fmt.Errorf("unknown atomic %q", atomicID)
	}
	pod, err := r.Exec.RunningPod(ctx, ns, host)
	if err != nil {
		return Result{}, err
	}
	res := Result{Atomic: a.ID, Technique: a.Technique, Host: host}
	start := time.Now()
	out, code, err := r.sh(ctx, ns, pod, host, a.Command)
	res.Duration = time.Since(start)
	if err != nil {
		return Result{}, err
	}
	res.Output = out
	res.ExitCode = code
	switch {
	case a.Check != "":
		_, checkCode, cerr := r.sh(ctx, ns, pod, host, a.Check)
		if cerr != nil {
			return Result{}, cerr
		}
		res.Checked = true
		res.Succeeded = checkCode == 0
	case a.ExpectFailure:
		res.Succeeded = code != 0
	default:
		res.Succeeded = code == 0
	}
	if a.Cleanup != "" {
		if _, _, cerr := r.sh(ctx, ns, pod, host, a.Cleanup); cerr == nil {
			res.CleanedUp = true
		}
	}
	return res, nil
}

const outputLimit = 16 << 10

// sh runs script with /bin/sh in the host container and returns the combined output (capped), the exit
// code, and an error only when the exec itself could not run.
func (r *Runner) sh(ctx context.Context, ns, pod, container, script string) (string, int, error) {
	stdout, stderr, err := r.Exec.Exec(ctx, ns, pod, container, []string{"/bin/sh", "-c", script}, nil)
	out := string(stdout)
	if len(stderr) > 0 {
		out += "\n" + string(stderr)
	}
	if len(out) > outputLimit {
		out = out[:outputLimit] + "\n…(truncated)"
	}
	if err != nil {
		if code, ok := exitCode(err); ok {
			return out, code, nil
		}
		return out, 0, err
	}
	return out, 0, nil
}
