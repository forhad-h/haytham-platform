// Package orchestrator drives a run through its lifecycle: create the range, wait until it is ready,
// and tear it down.
//
// Provisioning runs in background goroutines for now. Plan 05 of design/build-roadmap.md moves this
// into Temporal workflows so that a restart does not strand a run half-way.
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
)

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

	baseCtx context.Context
	cancel  context.CancelFunc
	wg      sync.WaitGroup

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

// Launch records a new run and starts provisioning its range in the background.
func (m *Manager) Launch(ctx context.Context, slug string, team uuid.UUID) (store.Run, error) {
	sc, ok := m.catalog[slug]
	if !ok {
		return store.Run{}, fmt.Errorf("%w: %q", ErrUnknownScenario, slug)
	}
	if team == uuid.Nil {
		return store.Run{}, ErrInvalidTeam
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
		m.provision(ctx, run, sc)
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

func (m *Manager) provision(ctx context.Context, run store.Run, sc scenario.Scenario) {
	log := m.log.With("run", run.ID, "scenario", sc.Slug, "namespace", run.Namespace)

	target := rangeprov.Target{RunID: run.ID, TeamID: run.TeamID}
	if _, err := m.ranges.Provision(ctx, target, sc); err != nil {
		m.fail(run, "provision: "+err.Error(), log)
		return
	}
	if err := m.ranges.WaitReady(ctx, run.Namespace, sc); err != nil {
		m.fail(run, "range did not become ready: "+err.Error(), log)
		return
	}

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
	current.Status, current.StartedAt = store.StatusRunning, &now
	if err := m.store.UpdateRun(m.baseCtx, current); err != nil {
		log.Error("mark run running", "err", err)
		return
	}
	log.Info("run is running")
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
	return m.withAccess(r), nil
}

// List returns all runs, newest first.
func (m *Manager) List(ctx context.Context) ([]store.Run, error) {
	runs, err := m.store.ListRuns(ctx)
	if err != nil {
		return nil, err
	}
	for i := range runs {
		runs[i] = m.withAccess(runs[i])
	}
	return runs, nil
}

// withAccess adds the gateway URLs to a running run.
func (m *Manager) withAccess(r store.Run) store.Run {
	if r.Status != store.StatusRunning {
		return r
	}
	if sc, ok := m.catalog[r.ScenarioSlug]; ok {
		r.Access = m.Gateway.AccessPoints(r.ID, sc)
	}
	return r
}

// Teardown removes a run's range. The run is marked completed once its namespace is gone. A run that
// failed is torn down too, so its leftovers are cleaned up, and keeps its failed status.
func (m *Manager) Teardown(ctx context.Context, id uuid.UUID) (store.Run, error) {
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
	m.wg.Wait()
}

// Wait blocks until background work finishes. Tests use it.
func (m *Manager) Wait() { m.wg.Wait() }
