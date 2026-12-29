package runflow

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/testsuite"

	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

type fakeRanges struct {
	mu           sync.Mutex
	calls        []string
	provisionErr error
	blockReady   bool
}

func (f *fakeRanges) record(c string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
}

func (f *fakeRanges) Provision(_ context.Context, t rangeprov.Target, _ scenario.Scenario) (string, error) {
	f.record("provision")
	return rangeprov.NamespaceFor(t.RunID), f.provisionErr
}

func (f *fakeRanges) WaitReady(ctx context.Context, _ string, _ scenario.Scenario) error {
	f.record("wait-ready")
	if f.blockReady {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (f *fakeRanges) Teardown(context.Context, string) error { f.record("teardown"); return nil }

func (f *fakeRanges) Scale(_ context.Context, _ string, n int32) error {
	if n == 0 {
		f.record("scale-0")
	} else {
		f.record("scale-1")
	}
	return nil
}

func (f *fakeRanges) joined() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, ",")
}

type provRec struct {
	seconds float64
	ok      bool
}

type env struct {
	*testsuite.TestWorkflowEnvironment
	t      *testing.T
	st     *store.Memory
	ranges *fakeRanges
	in     Input
	provMu sync.Mutex
	prov   []provRec
}

func (e *env) provisionMetrics() []provRec {
	e.provMu.Lock()
	defer e.provMu.Unlock()
	return append([]provRec(nil), e.prov...)
}

func newEnv(t *testing.T, ranges *fakeRanges) *env {
	t.Helper()
	var suite testsuite.WorkflowTestSuite
	e := suite.NewTestWorkflowEnvironment()
	st := store.NewMemory()
	sc := storetest.Scenario()
	ctx := context.Background()
	scID, _ := st.SyncScenario(ctx, sc)
	id := uuid.New()
	run := store.Run{
		ID: id, ScenarioID: scID, ScenarioSlug: sc.Slug, TeamID: uuid.New(), Status: store.StatusPending,
		CreatedAt: time.Now(), Namespace: rangeprov.NamespaceFor(id),
	}
	if err := st.CreateRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	ev := &env{t: t, st: st, ranges: ranges}
	e.RegisterWorkflow(RunWorkflow)
	e.RegisterActivity(&Activities{Store: st, Ranges: ranges, Catalog: scenario.Catalog{sc.Slug: sc},
		Metrics: func(seconds float64, ok bool) {
			ev.provMu.Lock()
			ev.prov = append(ev.prov, provRec{seconds: seconds, ok: ok})
			ev.provMu.Unlock()
		}})
	in := Input{RunID: id, Scenario: sc.Slug, TeamID: run.TeamID, Namespace: run.Namespace, TTL: time.Hour, ReadyTimeout: 10 * time.Minute}
	ev.TestWorkflowEnvironment, ev.in = e, in
	return ev
}

func (e *env) run() store.Run {
	e.t.Helper()
	r, err := e.st.GetRun(context.Background(), e.in.RunID)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) state() store.Status {
	e.t.Helper()
	v, err := e.QueryWorkflow(QueryState)
	if err != nil {
		e.t.Fatal(err)
	}
	var s store.Status
	if err := v.Get(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func (e *env) result() store.Status {
	e.t.Helper()
	if !e.IsWorkflowCompleted() {
		e.t.Fatal("workflow did not complete")
	}
	if err := e.GetWorkflowError(); err != nil {
		e.t.Fatal(err)
	}
	var s store.Status
	if err := e.GetWorkflowResult(&s); err != nil {
		e.t.Fatal(err)
	}
	return s
}

func TestRunsUntilTornDown(t *testing.T) {
	e := newEnv(t, &fakeRanges{})
	e.RegisterDelayedCallback(func() {
		if got := e.run(); got.Status != store.StatusRunning || got.StartedAt == nil || got.ExpiresAt == nil ||
			got.ExpiresAt.Sub(*got.StartedAt) != time.Hour {
			t.Errorf("run while running = %+v", got)
		}
		e.SignalWorkflow(SignalTeardown, nil)
	}, 10*time.Minute)
	e.ExecuteWorkflow(RunWorkflow, e.in)

	if s := e.result(); s != store.StatusCompleted {
		t.Fatalf("result = %s", s)
	}
	if got := e.run(); got.Status != store.StatusCompleted || got.EndedAt == nil || got.StatusReason != "" {
		t.Fatalf("final run = %+v", got)
	}
	if c := e.ranges.joined(); c != "provision,wait-ready,teardown" {
		t.Fatalf("calls = %s", c)
	}
}

func TestExpiresAfterTTL(t *testing.T) {
	e := newEnv(t, &fakeRanges{})
	e.ExecuteWorkflow(RunWorkflow, e.in)
	if s := e.result(); s != store.StatusCompleted {
		t.Fatalf("result = %s", s)
	}
	got := e.run()
	if got.StatusReason != "expired after 1h0m0s" || got.EndedAt == nil {
		t.Fatalf("expired run = %+v", got)
	}
	if !strings.HasSuffix(e.ranges.joined(), "teardown") {
		t.Fatalf("calls = %s", e.ranges.joined())
	}
}

func TestPauseAndResume(t *testing.T) {
	e := newEnv(t, &fakeRanges{})
	e.RegisterDelayedCallback(func() { e.SignalWorkflow(SignalPause, nil) }, time.Minute)
	e.RegisterDelayedCallback(func() {
		if s := e.state(); s != store.StatusPaused {
			t.Errorf("state after pause = %s", s)
		}
		if got := e.run(); got.Status != store.StatusPaused || got.StartedAt == nil {
			t.Errorf("run after pause = %+v", got)
		}
		e.SignalWorkflow(SignalPause, nil) // ignored: already paused
		e.SignalWorkflow(SignalResume, nil)
	}, 2*time.Minute)
	e.RegisterDelayedCallback(func() {
		if s := e.state(); s != store.StatusRunning {
			t.Errorf("state after resume = %s", s)
		}
		e.SignalWorkflow(SignalTeardown, nil)
	}, 3*time.Minute)
	e.ExecuteWorkflow(RunWorkflow, e.in)

	if s := e.result(); s != store.StatusCompleted {
		t.Fatalf("result = %s", s)
	}
	if c := e.ranges.joined(); c != "provision,wait-ready,scale-0,scale-1,wait-ready,teardown" {
		t.Fatalf("calls = %s", c)
	}
}

func TestTeardownWhileProvisioning(t *testing.T) {
	e := newEnv(t, &fakeRanges{blockReady: true})
	e.RegisterDelayedCallback(func() { e.SignalWorkflow(SignalTeardown, nil) }, time.Second)
	e.ExecuteWorkflow(RunWorkflow, e.in)
	if s := e.result(); s != store.StatusCompleted {
		t.Fatalf("result = %s", s)
	}
	if got := e.run(); got.Status != store.StatusCompleted || got.StartedAt != nil {
		t.Fatalf("run = %+v", got)
	}
	if !strings.HasSuffix(e.ranges.joined(), "teardown") {
		t.Fatalf("calls = %s", e.ranges.joined())
	}
}

func TestProvisionFailureFailsThenCleansUp(t *testing.T) {
	e := newEnv(t, &fakeRanges{provisionErr: errors.New("quota exceeded")})
	e.in.ReadyTimeout = time.Minute
	e.ExecuteWorkflow(RunWorkflow, e.in)
	if s := e.result(); s != store.StatusFailed {
		t.Fatalf("result = %s", s)
	}
	got := e.run()
	if got.Status != store.StatusFailed || !strings.Contains(got.StatusReason, "did not become ready") || got.EndedAt == nil {
		t.Fatalf("failed run = %+v", got)
	}
	if !strings.HasSuffix(e.ranges.joined(), "teardown") {
		t.Fatalf("calls = %s", e.ranges.joined())
	}
}

func TestProvisionMetricRecordedOnSuccess(t *testing.T) {
	e := newEnv(t, &fakeRanges{})
	e.RegisterDelayedCallback(func() { e.SignalWorkflow(SignalTeardown, nil) }, 10*time.Minute)
	e.ExecuteWorkflow(RunWorkflow, e.in)
	if s := e.result(); s != store.StatusCompleted {
		t.Fatalf("result = %s", s)
	}
	m := e.provisionMetrics()
	if len(m) != 1 || !m[0].ok {
		t.Fatalf("provision metrics = %+v, want one ok", m)
	}
}

func TestProvisionMetricRecordedOnFailure(t *testing.T) {
	e := newEnv(t, &fakeRanges{provisionErr: errors.New("quota exceeded")})
	e.in.ReadyTimeout = time.Minute
	e.ExecuteWorkflow(RunWorkflow, e.in)
	if s := e.result(); s != store.StatusFailed {
		t.Fatalf("result = %s", s)
	}
	m := e.provisionMetrics()
	if len(m) != 1 || m[0].ok {
		t.Fatalf("provision metrics = %+v, want one failure", m)
	}
}
