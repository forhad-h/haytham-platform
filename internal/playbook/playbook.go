// Package playbook runs attack playbooks: ordered chains of steps across ATT&CK tactics (Plan 17). A
// step runs an atomic technique test on a host (Plan 16) or a Caldera adversary operation (Plan 15).
// The catalogue is embedded (spec/playbooks.v1.json). A playbook runs step by step and stops at the
// first failing step unless that step is marked continueOnFailure.
package playbook

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/emulation"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/spec"
)

// Step types.
const (
	StepAtomic  = "atomic"
	StepCaldera = "caldera"
)

// Step is one move in a playbook.
type Step struct {
	Name      string `json:"name"`
	Tactic    string `json:"tactic"`
	Type      string `json:"type"`
	Host      string `json:"host,omitempty"`
	Atomic    string `json:"atomic,omitempty"`
	Adversary string `json:"adversary,omitempty"`
	// ContinueOnFailure keeps the chain going when this step fails.
	ContinueOnFailure bool `json:"continueOnFailure,omitempty"`
}

// Playbook is an ordered chain of steps.
type Playbook struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Steps       []Step `json:"steps"`
}

// NeedsEmulation reports whether the playbook has a Caldera step.
func (p Playbook) NeedsEmulation() bool {
	return slices.ContainsFunc(p.Steps, func(s Step) bool { return s.Type == StepCaldera })
}

// Catalogue is the set of known playbooks.
type Catalogue struct {
	Version   string     `json:"version"`
	Playbooks []Playbook `json:"playbooks"`
}

// Load parses and validates the embedded catalogue against the atomics catalogue (so every atomic step
// names a real test).
func Load(atomicCatalogue *atomics.Catalogue) (*Catalogue, error) {
	var c Catalogue
	if err := json.Unmarshal(spec.PlaybooksV1, &c); err != nil {
		return nil, fmt.Errorf("playbook catalogue: %w", err)
	}
	ids := map[string]bool{}
	for _, p := range c.Playbooks {
		if p.ID == "" || p.Name == "" || len(p.Steps) == 0 {
			return nil, fmt.Errorf("playbook %q is missing id, name or steps", p.ID)
		}
		if ids[p.ID] {
			return nil, fmt.Errorf("duplicate playbook id %q", p.ID)
		}
		ids[p.ID] = true
		for i, s := range p.Steps {
			switch s.Type {
			case StepAtomic:
				if s.Host == "" || s.Atomic == "" {
					return nil, fmt.Errorf("playbook %s step %d: an atomic step needs a host and an atomic", p.ID, i)
				}
				if _, ok := atomicCatalogue.Atomic(s.Atomic); !ok {
					return nil, fmt.Errorf("playbook %s step %d: unknown atomic %q", p.ID, i, s.Atomic)
				}
			case StepCaldera:
				if s.Adversary == "" {
					return nil, fmt.Errorf("playbook %s step %d: a caldera step needs an adversary", p.ID, i)
				}
			default:
				return nil, fmt.Errorf("playbook %s step %d: type %q must be atomic or caldera", p.ID, i, s.Type)
			}
		}
	}
	if len(c.Playbooks) == 0 {
		return nil, errors.New("catalogue has no playbooks")
	}
	return &c, nil
}

// Playbook returns the playbook with the given id.
func (c *Catalogue) Playbook(id string) (Playbook, bool) {
	i := slices.IndexFunc(c.Playbooks, func(p Playbook) bool { return p.ID == id })
	if i < 0 {
		return Playbook{}, false
	}
	return c.Playbooks[i], true
}

// AtomicRunner runs an atomic test on a host (internal/atomics.Runner).
type AtomicRunner interface {
	Run(ctx context.Context, ns, host, atomicID string) (atomics.Result, error)
}

// Emulator runs and polls Caldera operations (internal/emulation.Caldera).
type Emulator interface {
	StartOperation(ctx context.Context, ns, adversary, name string) (emulation.Operation, error)
	Operations(ctx context.Context, ns string) ([]emulation.Operation, error)
}

// Runner executes playbooks against a run.
type Runner struct {
	Atomics  AtomicRunner
	Emulator Emulator
	// OperationTimeout bounds how long a Caldera step waits for its operation; 0 means three minutes.
	OperationTimeout time.Duration
	// Poll is the gap between operation polls; 0 means five seconds.
	Poll time.Duration
}

// StepResult is what one step did.
type StepResult struct {
	Name      string `json:"name"`
	Tactic    string `json:"tactic"`
	Type      string `json:"type"`
	Host      string `json:"host,omitempty"`
	Technique string `json:"technique,omitempty"`
	Succeeded bool   `json:"succeeded"`
	Skipped   bool   `json:"skipped,omitempty"`
	Summary   string `json:"summary"`
}

// Result is a whole playbook run.
type Result struct {
	Playbook  string        `json:"playbook"`
	Steps     []StepResult  `json:"steps"`
	Completed bool          `json:"completed"`
	Duration  time.Duration `json:"duration_ns"`
}

// ErrNeedsEmulation is returned when a Caldera playbook runs against a range without a Caldera server.
var ErrNeedsEmulation = errors.New("this playbook has a Caldera step, but the run's scenario has no adversary emulation")

// Run executes playbook pb against the run in ns. It stops at the first failing step unless that step is
// continueOnFailure; later steps are then marked skipped.
func (r *Runner) Run(ctx context.Context, ns string, sc scenario.Scenario, pb Playbook) (Result, error) {
	if pb.NeedsEmulation() && (r.Emulator == nil || sc.Emulation == nil) {
		return Result{}, ErrNeedsEmulation
	}
	res := Result{Playbook: pb.ID, Steps: make([]StepResult, 0, len(pb.Steps)), Completed: true}
	start := time.Now()
	stopped := false
	for _, step := range pb.Steps {
		if stopped {
			res.Steps = append(res.Steps, StepResult{Name: step.Name, Tactic: step.Tactic, Type: step.Type, Host: step.Host, Skipped: true, Summary: "skipped after an earlier step failed"})
			continue
		}
		sr, err := r.runStep(ctx, ns, step)
		if err != nil {
			return Result{}, err
		}
		res.Steps = append(res.Steps, sr)
		if !sr.Succeeded && !step.ContinueOnFailure {
			stopped = true
			res.Completed = false
		}
	}
	res.Duration = time.Since(start)
	return res, nil
}

func (r *Runner) runStep(ctx context.Context, ns string, step Step) (StepResult, error) {
	sr := StepResult{Name: step.Name, Tactic: step.Tactic, Type: step.Type, Host: step.Host}
	switch step.Type {
	case StepAtomic:
		ar, err := r.Atomics.Run(ctx, ns, step.Host, step.Atomic)
		if err != nil {
			return StepResult{}, err
		}
		sr.Technique = ar.Technique
		sr.Succeeded = ar.Succeeded
		sr.Summary = fmt.Sprintf("%s on %s: exit %d", ar.Atomic, ar.Host, ar.ExitCode)
		return sr, nil
	case StepCaldera:
		return r.runCaldera(ctx, ns, step)
	default:
		return StepResult{}, fmt.Errorf("unknown step type %q", step.Type)
	}
}

func (r *Runner) runCaldera(ctx context.Context, ns string, step Step) (StepResult, error) {
	sr := StepResult{Name: step.Name, Tactic: step.Tactic, Type: step.Type}
	op, err := r.Emulator.StartOperation(ctx, ns, step.Adversary, "playbook: "+step.Name)
	if err != nil {
		return StepResult{}, err
	}
	timeout := r.OperationTimeout
	if timeout <= 0 {
		timeout = 3 * time.Minute
	}
	poll := r.Poll
	if poll <= 0 {
		poll = 5 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		ops, err := r.Emulator.Operations(ctx, ns)
		if err != nil {
			return StepResult{}, err
		}
		cur, ok := findOp(ops, op.ID)
		if ok && (cur.State == "finished" || cur.State == "cleanup" || cur.Succeeded > 0 || cur.Failed > 0) {
			sr.Succeeded = cur.Succeeded > 0
			sr.Summary = fmt.Sprintf("adversary %s: %d ran, %d failed, state %s", step.Adversary, cur.Succeeded, cur.Failed, cur.State)
			if cur.State != "finished" && cur.State != "cleanup" {
				// Report what ran so far without waiting for the whole operation to close.
				sr.Summary += " (still running)"
			}
			return sr, nil
		}
		if time.Now().After(deadline) {
			sr.Summary = fmt.Sprintf("adversary %s did not report an executed ability within %s", step.Adversary, timeout)
			return sr, nil
		}
		select {
		case <-ctx.Done():
			return StepResult{}, ctx.Err()
		case <-time.After(poll):
		}
	}
}

func findOp(ops []emulation.Operation, id string) (emulation.Operation, bool) {
	i := slices.IndexFunc(ops, func(o emulation.Operation) bool { return o.ID == id })
	if i < 0 {
		return emulation.Operation{}, false
	}
	return ops[i], true
}
