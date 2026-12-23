package bench

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
)

type fakeProv struct {
	mu        sync.Mutex
	provision int
	torn      []string
	failNth   int
	waits     int
}

func (f *fakeProv) Provision(_ context.Context, t rangeprov.Target, _ scenario.Scenario) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.provision++
	return rangeprov.NamespaceFor(t.RunID), nil
}

func (f *fakeProv) WaitReady(ctx context.Context, ns string, _ scenario.Scenario) error {
	f.mu.Lock()
	f.waits++
	fail := f.waits == f.failNth
	f.mu.Unlock()
	if fail {
		return errors.New("image pull backoff")
	}
	select {
	case <-time.After(10 * time.Millisecond):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fakeProv) Teardown(_ context.Context, ns string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.torn = append(f.torn, ns)
	return nil
}

func sc(hosts int) scenario.Scenario {
	s := scenario.Scenario{Slug: "tiny"}
	for range hosts {
		s.Hosts = append(s.Hosts, scenario.Host{Name: "h"})
	}
	return s
}

func TestRun(t *testing.T) {
	f := &fakeProv{}
	res, err := Run(context.Background(), f, sc(5), Options{Hosts: 50, Timeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	if res.Ranges != 10 || res.Hosts != 50 || !res.OK() || res.AllReady <= 0 || res.P50 > res.AllReady {
		t.Errorf("result = %+v", res)
	}
	if len(f.torn) != 10 {
		t.Errorf("tore down %d ranges, want 10", len(f.torn))
	}
	// 48 hosts with 5 per range still needs 10 ranges.
	if res, _ := Run(context.Background(), &fakeProv{}, sc(5), Options{Hosts: 48, Timeout: time.Minute}); res.Ranges != 10 {
		t.Errorf("ranges = %d", res.Ranges)
	}
}

func TestRunReportsFailuresAndKeeps(t *testing.T) {
	f := &fakeProv{failNth: 3}
	res, err := Run(context.Background(), f, sc(2), Options{Hosts: 6, Timeout: time.Minute, Keep: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.OK() || res.AllReady != 0 {
		t.Errorf("a failed range must fail the benchmark: %+v", res)
	}
	if len(f.torn) != 0 {
		t.Error("Keep tore ranges down")
	}
}
