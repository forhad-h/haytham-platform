// Package orchestrator drives a run through its lifecycle in process: create the range, wait until it
// is ready, tear it down when asked or when it expires.
//
// This is the development lifecycle: state lives in goroutines, so a restart strands runs that were
// starting and forgets expiry timers. The durable lifecycle is internal/runflow, on Temporal (Plan 05);
// both implement the API's Runs interface.
package orchestrator

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
)

// Errors returned to API callers.
var (
	ErrUnknownScenario = errors.New("unknown scenario")
	ErrInvalidTeam     = errors.New("team_id is required")
	ErrRunEnded        = errors.New("run has already ended")
	ErrInvalidDuration = errors.New("duration_minutes must be between 1 and 1440")
	ErrNotSupported    = errors.New("not supported by the in-process lifecycle; run the orchestrator with Temporal")
	ErrBadState        = errors.New("run is not in a state that allows this")
)

// MaxDuration caps how long a run may live.
const MaxDuration = 24 * time.Hour

// Duration resolves a requested run duration: zero means the scenario's own.
func Duration(sc scenario.Scenario, requested time.Duration) (time.Duration, error) {
	if requested == 0 {
		return time.Duration(sc.DurationMinutes) * time.Minute, nil
	}
	if requested < time.Minute || requested > MaxDuration {
		return 0, ErrInvalidDuration
	}
	return requested, nil
}

// WithAccess adds the gateway URLs to a running run of a known scenario.
func WithAccess(gw rangeprov.Gateway, catalog scenario.Catalog, r store.Run) store.Run {
	if r.Status != store.StatusRunning {
		return r
	}
	if sc, ok := catalog[r.ScenarioSlug]; ok {
		r.Access = gw.AccessPoints(r.ID, sc)
	}
	return r
}

// Ranges is the part of rangeprov.Provisioner the orchestrator uses.
type Ranges interface {
	Provision(ctx context.Context, t rangeprov.Target, sc scenario.Scenario) (string, error)
	WaitReady(ctx context.Context, ns string, sc scenario.Scenario) error
	Teardown(ctx context.Context, ns string) error
}

// Manager owns run lifecycles.
type Manager struct {
	store        store.Store
	ranges       Ranges
	catalog      scenario.Catalog
	scenarioIDs  map[string]uuid.UUID
	log          *slog.Logger
	ReadyTimeout time.Duration
	Now          func() time.Time
	// Gateway turns a running run into the URLs trainees open. Zero means no gateway routes.
	Gateway rangeprov.Gateway
	// ProvisionObserver, when set, is called at the start of each range provisioning; the function it
	// returns is called once with the outcome when provisioning finishes, so platform metrics can time
	// it (Plan 14's provisioning-duration histogram). Nil disables timing.
	ProvisionObserver func() func(ok bool)

	baseCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup // provisioning and teardown; Wait waits for these
	timers  sync.WaitGroup // expiry timers; only Close waits for these

	mu       sync.Mutex
	inflight map[uuid.UUID]*provisioning
}

// provisioning tracks a run whose range is still being created.
type provisioning struct {
	cancel   context.CancelFunc
	done     chan struct{}
	stopping bool // a teardown was requested; do not mark the run running or failed
}

// New syncs the catalogue into the store and returns a Manager.
func New(ctx context.Context, st store.Store, ranges Ranges, catalog scenario.Catalog, log *slog.Logger) (*Manager, error) {
	ids := make(map[string]uuid.UUID, len(catalog))
	for slug, sc := range catalog {
		id, err := st.SyncScenario(ctx, sc)
		if err != nil {
			return nil, fmt.Errorf("sync scenario %s: %w", slug, err)
		}
		ids[slug] = id
	}
	base, cancel := context.WithCancel(context.Background())
	return &Manager{
		store: st, ranges: ranges, catalog: catalog, scenarioIDs: ids, log: log,
		ReadyTimeout: 10 * time.Minute,
		Now:          func() time.Time { return time.Now().UTC() },
		baseCtx:      base, cancel: cancel,
		inflight: map[uuid.UUID]*provisioning{},
	}, nil
}

// Scenarios lists the catalogue.
func (m *Manager) Scenarios() []scenario.Scenario { return m.catalog.List() }

// Launch records a new run and starts provisioning its range in the background. The range is torn
// down after duration (zero: the scenario's duration) once it is running.
func (m *Manager) Launch(ctx context.Context, slug string, team uuid.UUID, duration time.Duration) (store.Run, error) {
	sc, ok := m.catalog[slug]
	if !ok {
		return store.Run{}, fmt.Errorf("%w: %q", ErrUnknownScenario, slug)
	}
	if team == uuid.Nil {
		return store.Run{}, ErrInvalidTeam
	}
	ttl, err := Duration(sc, duration)
	if err != nil {
		return store.Run{}, err
	}
	id := uuid.New()
	run := store.Run{
		ID: id, ScenarioID: m.scenarioIDs[slug], ScenarioSlug: slug, TeamID: team,
		Status: store.StatusPending, CreatedAt: m.Now(), Namespace: rangeprov.NamespaceFor(id),
	}
	if err := m.store.CreateRun(ctx, run); err != nil {
		return store.Run{}, err
	}
	ctx, cancel := context.WithTimeout(m.baseCtx, m.ReadyTimeout)
	p := &provisioning{cancel: cancel, done: make(chan struct{})}
	m.mu.Lock()
	m.inflight[id] = p
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		defer func() {
			cancel()
			m.mu.Lock()
			delete(m.inflight, id)
			m.mu.Unlock()
			close(p.done)
		}()
		m.provision(ctx, run, sc, ttl)
	}()
	return run, nil
}

// stopping reports whether a teardown was requested for a run that is still provisioning.
func (m *Manager) stopping(id uuid.UUID) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.inflight[id]
	return ok && p.stopping
}

func (m *Manager) provision(ctx context.Context, run store.Run, sc scenario.Scenario, ttl time.Duration) {
	log := m.log.With("run", run.ID, "scenario", sc.Slug, "namespace", run.Namespace)

	// Time provisioning for platform metrics (Plan 14). recordProvision fires once: on either failure, or
	// when the range is ready.
	var stopTimer func(ok bool)
	if m.ProvisionObserver != nil {
		stopTimer = m.ProvisionObserver()
	}
	recordProvision := func(ok bool) {
		if stopTimer != nil {
			stopTimer(ok)
			stopTimer = nil
		}
	}

	target := rangeprov.Target{RunID: run.ID, TeamID: run.TeamID}
	if _, err := m.ranges.Provision(ctx, target, sc); err != nil {
		recordProvision(false)
		m.fail(run, "provision: "+err.Error(), log)
		return
	}
	if err := m.ranges.WaitReady(ctx, run.Namespace, sc); err != nil {
		recordProvision(false)
		m.fail(run, "range did not become ready: "+err.Error(), log)
		return
	}
	recordProvision(true)

	// Re-read: the run may have been torn down while it was starting.
	current, err := m.store.GetRun(m.baseCtx, run.ID)
	if err != nil {
		log.Error("reload run", "err", err)
		return
	}
	if current.Status != store.StatusPending || m.stopping(run.ID) {
		return
	}
	now := m.Now()
	expires := now.Add(ttl)
	current.Status, current.StartedAt, current.ExpiresAt = store.StatusRunning, &now, &expires
	if err := m.store.UpdateRun(m.baseCtx, current); err != nil {
		log.Error("mark run running", "err", err)
		return
	}
	log.Info("run is running", "expires_at", expires)

	m.timers.Add(1)
	go func() {
		defer m.timers.Done()
		timer := time.NewTimer(ttl)
		defer timer.Stop()
		select {
		case <-timer.C:
			if _, err := m.teardown(m.baseCtx, run.ID, fmt.Sprintf("expired after %s", ttl)); err != nil && !errors.Is(err, ErrRunEnded) {
				log.Error("expire run", "err", err)
			}
		case <-m.baseCtx.Done():
		}
	}()
}

func (m *Manager) fail(run store.Run, reason string, log *slog.Logger) {
	if m.stopping(run.ID) {
		log.Info("provisioning stopped by teardown")
		return
	}
	log.Error("run failed", "reason", reason)
	current, err := m.store.GetRun(m.baseCtx, run.ID)
	if err != nil {
		log.Error("reload run", "err", err)
		return
	}
	if current.Status != store.StatusPending {
		return
	}
	now := m.Now()
	current.Status, current.StatusReason, current.EndedAt = store.StatusFailed, reason, &now
	if err := m.store.UpdateRun(m.baseCtx, current); err != nil {
		log.Error("mark run failed", "err", err)
	}
}

// Get returns one run.
func (m *Manager) Get(ctx context.Context, id uuid.UUID) (store.Run, error) {
	r, err := m.store.GetRun(ctx, id)
	if err != nil {
		return r, err
	}
	return WithAccess(m.Gateway, m.catalog, r), nil
}

// List returns all runs, newest first.
func (m *Manager) List(ctx context.Context) ([]store.Run, error) {
	runs, err := m.store.ListRuns(ctx)
	if err != nil {
		return nil, err
	}
	for i := range runs {
		runs[i] = WithAccess(m.Gateway, m.catalog, runs[i])
	}
	return runs, nil
}

// Teardown removes a run's range. The run is marked completed once its namespace is gone. A run that
// failed is torn down too, so its leftovers are cleaned up, and keeps its failed status.
func (m *Manager) Teardown(ctx context.Context, id uuid.UUID) (store.Run, error) {
	return m.teardown(ctx, id, "")
}

// Pause is not available in process: scaling a range down and back needs the durable lifecycle.
func (m *Manager) Pause(context.Context, uuid.UUID) (store.Run, error) {
	return store.Run{}, ErrNotSupported
}

// Resume is not available in process.
func (m *Manager) Resume(context.Context, uuid.UUID) (store.Run, error) {
	return store.Run{}, ErrNotSupported
}

// teardown removes the range; reason, when set, is recorded as the run's status reason.
func (m *Manager) teardown(ctx context.Context, id uuid.UUID, reason string) (store.Run, error) {
	run, err := m.store.GetRun(ctx, id)
	if err != nil {
		return store.Run{}, err
	}
	if run.Status == store.StatusCompleted {
		return run, ErrRunEnded
	}

	// Stop any provisioning still under way and let it finish before deleting, so nothing is
	// created after the namespace is gone.
	var wait <-chan struct{}
	m.mu.Lock()
	if p, ok := m.inflight[id]; ok {
		p.stopping = true
		p.cancel()
		wait = p.done
	}
	m.mu.Unlock()

	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		if wait != nil {
			<-wait
		}
		ctx, cancel := context.WithTimeout(m.baseCtx, m.ReadyTimeout)
		defer cancel()
		log := m.log.With("run", run.ID, "namespace", run.Namespace)
		if err := m.ranges.Teardown(ctx, run.Namespace); err != nil {
			log.Error("teardown failed", "err", err)
			return
		}
		current, err := m.store.GetRun(m.baseCtx, run.ID)
		if err != nil {
			log.Error("reload run", "err", err)
			return
		}
		now := m.Now()
		if current.Status != store.StatusFailed {
			current.Status = store.StatusCompleted
			if reason != "" {
				current.StatusReason = reason
			}
		}
		if current.EndedAt == nil {
			current.EndedAt = &now
		}
		if err := m.store.UpdateRun(m.baseCtx, current); err != nil {
			log.Error("mark run completed", "err", err)
			return
		}
		log.Info("run torn down")
	}()
	return run, nil
}

// Close stops background work and waits for it to return.
func (m *Manager) Close() {
	m.cancel()
	m.timers.Wait()
	m.wg.Wait()
}

// Wait blocks until provisioning and teardowns finish (not expiry timers). Tests use it.
func (m *Manager) Wait() { m.wg.Wait() }
