package playbook

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/forhad-h/haytham-platform/internal/atomics"
	"github.com/forhad-h/haytham-platform/internal/emulation"
	"github.com/forhad-h/haytham-platform/internal/scenario"
)

func catalogue(t *testing.T) *Catalogue {
	t.Helper()
	ac, err := atomics.Load()
	if err != nil {
		t.Fatal(err)
	}
	c, err := Load(ac)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type fakeAtomics struct {
	fail map[string]bool // atomic id -> report failure
	ran  []string
}

func (f *fakeAtomics) Run(_ context.Context, _, host, id string) (atomics.Result, error) {
	f.ran = append(f.ran, id)
	return atomics.Result{Atomic: id, Host: host, Technique: "T0000", Succeeded: !f.fail[id], ExitCode: boolToInt(f.fail[id])}, nil
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func TestLoadCatalogue(t *testing.T) {
	c := catalogue(t)
	if len(c.Playbooks) < 2 {
		t.Fatalf("playbooks = %d", len(c.Playbooks))
	}
	if _, ok := c.Playbook("linux-recon-sweep"); !ok {
		t.Error("linux-recon-sweep missing")
	}
	caldera, _ := c.Playbook("caldera-discovery")
	if !caldera.NeedsEmulation() {
		t.Error("caldera-discovery should need emulation")
	}
	recon, _ := c.Playbook("linux-recon-sweep")
	if recon.NeedsEmulation() {
		t.Error("linux-recon-sweep should not need emulation")
	}
}

func TestRunStopsAtFailingStep(t *testing.T) {
	c := catalogue(t)
	pb, _ := c.Playbook("execution-and-cleanup") // 2 atomic steps, neither continueOnFailure
	f := &fakeAtomics{fail: map[string]bool{"t1059004-shell-marker": true}}
	r := &Runner{Atomics: f}
	res, err := r.Run(context.Background(), "ns", scenario.Scenario{}, pb)
	if err != nil {
		t.Fatal(err)
	}
	if res.Completed {
		t.Error("playbook with a failing first step should not complete")
	}
	if len(res.Steps) != 2 || res.Steps[0].Succeeded || !res.Steps[1].Skipped {
		t.Errorf("steps = %+v", res.Steps)
	}
	if len(f.ran) != 1 {
		t.Errorf("ran %v, want only the first step", f.ran)
	}
}

func TestRunContinueOnFailure(t *testing.T) {
	c := catalogue(t)
	pb, _ := c.Playbook("linux-recon-sweep")
	// The process-list step is continueOnFailure, so a failure there does not stop the chain.
	f := &fakeAtomics{fail: map[string]bool{"t1057-process-list": true}}
	r := &Runner{Atomics: f}
	res, err := r.Run(context.Background(), "ns", scenario.Scenario{}, pb)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Completed {
		t.Errorf("a continueOnFailure step should not stop the chain: %+v", res.Steps)
	}
	if len(f.ran) != len(pb.Steps) {
		t.Errorf("ran %d steps, want %d", len(f.ran), len(pb.Steps))
	}
}

type fakeEmu struct {
	started string
	polls   int
}

func (f *fakeEmu) StartOperation(_ context.Context, _, adversary, _ string) (emulation.Operation, error) {
	f.started = adversary
	return emulation.Operation{ID: "op1", Adversary: adversary, State: "running"}, nil
}

func (f *fakeEmu) Operations(context.Context, string) ([]emulation.Operation, error) {
	f.polls++
	if f.polls >= 2 {
		return []emulation.Operation{{ID: "op1", State: "finished", Succeeded: 3}}, nil
	}
	return []emulation.Operation{{ID: "op1", State: "running"}}, nil
}

func TestRunCalderaStep(t *testing.T) {
	c := catalogue(t)
	pb, _ := c.Playbook("caldera-discovery")
	emu := &fakeEmu{}
	r := &Runner{Emulator: emu, Poll: time.Millisecond}
	sc := scenario.Scenario{Emulation: &scenario.Emulation{Agents: []string{"dvwa"}}}
	res, err := r.Run(context.Background(), "ns", sc, pb)
	if err != nil {
		t.Fatal(err)
	}
	if emu.started != "Discovery" || !res.Completed || !res.Steps[0].Succeeded {
		t.Errorf("caldera step = %+v (started %q)", res.Steps, emu.started)
	}
}

func TestRunCalderaNeedsEmulation(t *testing.T) {
	c := catalogue(t)
	pb, _ := c.Playbook("caldera-discovery")
	r := &Runner{Atomics: &fakeAtomics{}}
	if _, err := r.Run(context.Background(), "ns", scenario.Scenario{}, pb); !errors.Is(err, ErrNeedsEmulation) {
		t.Errorf("err = %v", err)
	}
}
