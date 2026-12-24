package orchestrator

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

// fakeRanges records calls and lets a test control readiness.
type fakeRanges struct {
	mu           sync.Mutex
	provisioned  []string
	tornDown     []string
	provisionErr error
	ready        chan struct{} // WaitReady blocks until closed or ctx ends
}

func (f *fakeRanges) Provision(_ context.Context, t rangeprov.Target, _ scenario.Scenario) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ns := rangeprov.NamespaceFor(t.RunID)
	f.provisioned = append(f.provisioned, ns)
	return ns, f.provisionErr
}

func (f *fakeRanges) WaitReady(ctx context.Context, _ string, _ scenario.Scenario) error {
	select {
	case <-f.ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (f *fakeRanges) Teardown(_ context.Context, ns string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tornDown = append(f.tornDown, ns)
	return nil
}

func newManager(t *testing.T, f *fakeRanges) (*Manager, scenario.Scenario) {
	t.Helper()
	sc := storetest.Scenario()
	m, err := New(context.Background(), store.NewMemory(), f, scenario.Catalog{sc.Slug: sc},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	return m, sc
}

func status(t *testing.T, m *Manager, id uuid.UUID) store.Run {
	t.Helper()
	r, err := m.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestLaunchReachesRunningThenCompleted(t *testing.T) {
	ctx := context.Background()
	f := &fakeRanges{ready: make(chan struct{})}
	close(f.ready)
	m, sc := newManager(t, f)

	run, err := m.Launch(ctx, sc.Slug, uuid.New(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if run.Status != store.StatusPending || run.Namespace != rangeprov.NamespaceFor(run.ID) {
		t.Fatalf("launched run = %+v", run)
	}
	m.Wait()
	if got := status(t, m, run.ID); got.Status != store.StatusRunning || got.StartedAt == nil {
		t.Fatalf("after provisioning = %+v", got)
	}

	if _, err := m.Teardown(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	got := status(t, m, run.ID)
	if got.Status != store.StatusCompleted || got.EndedAt == nil {
		t.Fatalf("after teardown = %+v", got)
	}
	if len(f.tornDown) != 1 || f.tornDown[0] != run.Namespace {
		t.Fatalf("torn down = %v", f.tornDown)
	}
	if _, err := m.Teardown(ctx, run.ID); !errors.Is(err, ErrRunEnded) {
		t.Fatalf("second teardown err = %v", err)
	}
}

func TestLaunchValidation(t *testing.T) {
	m, sc := newManager(t, &fakeRanges{ready: make(chan struct{})})
	if _, err := m.Launch(context.Background(), "nope", uuid.New(), 0); !errors.Is(err, ErrUnknownScenario) {
		t.Fatalf("err = %v", err)
	}
	if _, err := m.Launch(context.Background(), sc.Slug, uuid.Nil, 0); !errors.Is(err, ErrInvalidTeam) {
		t.Fatalf("err = %v", err)
	}
}

func TestProvisionFailureMarksRunFailed(t *testing.T) {
	f := &fakeRanges{ready: make(chan struct{}), provisionErr: errors.New("quota exceeded")}
	m, sc := newManager(t, f)
	run, _ := m.Launch(context.Background(), sc.Slug, uuid.New(), 0)
	m.Wait()
	got := status(t, m, run.ID)
	if got.Status != store.StatusFailed || got.StatusReason == "" || got.EndedAt == nil {
		t.Fatalf("run = %+v", got)
	}
}

func TestReadyTimeoutMarksRunFailed(t *testing.T) {
	f := &fakeRanges{ready: make(chan struct{})}
	m, sc := newManager(t, f)
	m.ReadyTimeout = 50 * time.Millisecond
	run, _ := m.Launch(context.Background(), sc.Slug, uuid.New(), 0)
	m.Wait()
	if got := status(t, m, run.ID); got.Status != store.StatusFailed {
		t.Fatalf("run = %+v", got)
	}
}

func TestTeardownWhileProvisioning(t *testing.T) {
	ctx := context.Background()
	f := &fakeRanges{ready: make(chan struct{})} // never ready
	m, sc := newManager(t, f)
	run, _ := m.Launch(ctx, sc.Slug, uuid.New(), 0)

	if _, err := m.Teardown(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	m.Wait()
	got := status(t, m, run.ID)
	if got.Status != store.StatusCompleted {
		t.Fatalf("a run torn down while starting should end completed, got %+v", got)
	}
	if len(f.tornDown) != 1 {
		t.Fatalf("torn down = %v", f.tornDown)
	}
}

func TestRunningRunListsGatewayAccess(t *testing.T) {
	ctx := context.Background()
	f := &fakeRanges{ready: make(chan struct{})}
	m, sc := newManager(t, f)
	sc.Hosts[0].Ports[0].Expose = true
	m.catalog[sc.Slug] = sc
	m.Gateway = rangeprov.DefaultGateway()

	run, err := m.Launch(ctx, sc.Slug, uuid.New(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if r := status(t, m, run.ID); len(r.Access) != 0 {
		t.Fatalf("pending run has access %v", r.Access)
	}
	close(f.ready)
	m.Wait()
	r := status(t, m, run.ID)
	if r.Status != store.StatusRunning || len(r.Access) != 2 {
		t.Fatalf("running run = %+v", r)
	}
	list, _ := m.List(ctx)
	if len(list[0].Access) != 2 {
		t.Fatalf("listed run access = %v", list[0].Access)
	}
}

func TestRunExpires(t *testing.T) {
	ctx := context.Background()
	f := &fakeRanges{ready: make(chan struct{})}
	close(f.ready)
	m, sc := newManager(t, f)
	if _, err := m.Launch(ctx, sc.Slug, uuid.New(), 30*time.Second); !errors.Is(err, ErrInvalidDuration) {
		t.Fatalf("short duration err = %v", err)
	}
	if _, err := m.Launch(ctx, sc.Slug, uuid.New(), 25*time.Hour); !errors.Is(err, ErrInvalidDuration) {
		t.Fatalf("long duration err = %v", err)
	}
	run, err := m.Launch(ctx, sc.Slug, uuid.New(), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	// Shorten the wait: rewrite the timer by tearing down through the expiry path directly.
	deadline := time.Now().Add(5 * time.Second)
	for status(t, m, run.ID).Status != store.StatusRunning {
		if time.Now().After(deadline) {
			t.Fatal("run never started")
		}
		time.Sleep(5 * time.Millisecond)
	}
	r := status(t, m, run.ID)
	if r.ExpiresAt == nil || r.ExpiresAt.Sub(*r.StartedAt) != time.Minute {
		t.Fatalf("expires_at = %v (started %v)", r.ExpiresAt, r.StartedAt)
	}
	if _, err := m.teardown(ctx, run.ID, "expired after 1m0s"); err != nil {
		t.Fatal(err)
	}
	m.cancel() // stop the real timer
	m.Wait()
	if r := status(t, m, run.ID); r.Status != store.StatusCompleted || r.StatusReason != "expired after 1m0s" {
		t.Fatalf("expired run = %+v", r)
	}
	if _, err := m.Pause(ctx, run.ID); !errors.Is(err, ErrNotSupported) {
		t.Fatalf("pause err = %v", err)
	}
}

func TestProvisionObserverRecordsOutcome(t *testing.T) {
	ctx := context.Background()

	// Success: the observer fires once with ok=true after the range is ready.
	f := &fakeRanges{ready: make(chan struct{})}
	close(f.ready)
	m, sc := newManager(t, f)
	var mu sync.Mutex
	var outcomes []bool
	m.ProvisionObserver = func() func(ok bool) {
		return func(ok bool) { mu.Lock(); outcomes = append(outcomes, ok); mu.Unlock() }
	}
	run, err := m.Launch(ctx, sc.Slug, uuid.New(), 0)
	if err != nil {
		t.Fatal(err)
	}
	m.Wait()
	mu.Lock()
	got := append([]bool(nil), outcomes...)
	mu.Unlock()
	if len(got) != 1 || !got[0] {
		t.Fatalf("success outcomes = %v, want [true]", got)
	}
	_ = run

	// Failure: Provision errors, so the observer fires once with ok=false.
	ff := &fakeRanges{ready: make(chan struct{}), provisionErr: errors.New("boom")}
	mf, scf := newManager(t, ff)
	var fmu sync.Mutex
	var fout []bool
	mf.ProvisionObserver = func() func(ok bool) {
		return func(ok bool) { fmu.Lock(); fout = append(fout, ok); fmu.Unlock() }
	}
	if _, err := mf.Launch(ctx, scf.Slug, uuid.New(), 0); err != nil {
		t.Fatal(err)
	}
	mf.Wait()
	fmu.Lock()
	gotF := append([]bool(nil), fout...)
	fmu.Unlock()
	if len(gotF) != 1 || gotF[0] {
		t.Fatalf("failure outcomes = %v, want [false]", gotF)
	}
}
