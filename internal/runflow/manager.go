package runflow

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/api/serviceerror"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/worker"

	"github.com/forhad-h/haytham-platform/internal/orchestrator"
	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
)

// Manager implements the API's run lifecycle on Temporal: it records runs, starts their workflows and
// sends them signals. Reads come from the store, which the workflows keep up to date.
type Manager struct {
	client       client.Client
	store        store.Store
	catalog      scenario.Catalog
	scenarioIDs  map[string]uuid.UUID
	log          *slog.Logger
	Gateway      rangeprov.Gateway
	TaskQueue    string
	ReadyTimeout time.Duration
	Now          func() time.Time
}

// NewManager syncs the catalogue into the store and returns a Manager.
func NewManager(ctx context.Context, c client.Client, st store.Store, catalog scenario.Catalog, log *slog.Logger) (*Manager, error) {
	ids := make(map[string]uuid.UUID, len(catalog))
	for slug, sc := range catalog {
		id, err := st.SyncScenario(ctx, sc)
		if err != nil {
			return nil, fmt.Errorf("sync scenario %s: %w", slug, err)
		}
		ids[slug] = id
	}
	return &Manager{
		client: c, store: st, catalog: catalog, scenarioIDs: ids, log: log,
		TaskQueue: TaskQueue, ReadyTimeout: 10 * time.Minute,
		Now: func() time.Time { return time.Now().UTC() },
	}, nil
}

// NewWorker registers the workflow and activities on the task queue. The caller starts and stops it.
func NewWorker(c client.Client, taskQueue string, acts *Activities) worker.Worker {
	w := worker.New(c, taskQueue, worker.Options{})
	w.RegisterWorkflow(RunWorkflow)
	w.RegisterActivity(acts)
	return w
}

// Scenarios lists the catalogue.
func (m *Manager) Scenarios() []scenario.Scenario { return m.catalog.List() }

// Launch records a run and starts its workflow.
func (m *Manager) Launch(ctx context.Context, slug string, team uuid.UUID, duration time.Duration) (store.Run, error) {
	sc, ok := m.catalog[slug]
	if !ok {
		return store.Run{}, fmt.Errorf("%w: %q", orchestrator.ErrUnknownScenario, slug)
	}
	if team == uuid.Nil {
		return store.Run{}, orchestrator.ErrInvalidTeam
	}
	ttl, err := orchestrator.Duration(sc, duration)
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
	in := Input{RunID: id, Scenario: slug, TeamID: team, Namespace: run.Namespace, TTL: ttl, ReadyTimeout: m.ReadyTimeout}
	opts := client.StartWorkflowOptions{ID: WorkflowID(id), TaskQueue: m.TaskQueue}
	if _, err := m.client.ExecuteWorkflow(ctx, opts, RunWorkflow, in); err != nil {
		now := m.Now()
		run.Status, run.StatusReason, run.EndedAt = store.StatusFailed, "could not start workflow: "+err.Error(), &now
		_ = m.store.UpdateRun(context.WithoutCancel(ctx), run)
		return store.Run{}, fmt.Errorf("start workflow: %w", err)
	}
	return run, nil
}

// Get returns one run.
func (m *Manager) Get(ctx context.Context, id uuid.UUID) (store.Run, error) {
	r, err := m.store.GetRun(ctx, id)
	if err != nil {
		return r, err
	}
	return orchestrator.WithAccess(m.Gateway, m.catalog, r), nil
}

// List returns all runs, newest first.
func (m *Manager) List(ctx context.Context) ([]store.Run, error) {
	runs, err := m.store.ListRuns(ctx)
	if err != nil {
		return nil, err
	}
	for i := range runs {
		runs[i] = orchestrator.WithAccess(m.Gateway, m.catalog, runs[i])
	}
	return runs, nil
}

// Teardown asks the run's workflow to remove its range.
func (m *Manager) Teardown(ctx context.Context, id uuid.UUID) (store.Run, error) {
	return m.signal(ctx, id, SignalTeardown, func(s store.Status) bool { return s != store.StatusCompleted }, orchestrator.ErrRunEnded)
}

// Pause scales a running range to zero; its namespace, routes and data stay.
func (m *Manager) Pause(ctx context.Context, id uuid.UUID) (store.Run, error) {
	return m.signal(ctx, id, SignalPause, func(s store.Status) bool { return s == store.StatusRunning }, orchestrator.ErrBadState)
}

// Resume brings a paused range back.
func (m *Manager) Resume(ctx context.Context, id uuid.UUID) (store.Run, error) {
	return m.signal(ctx, id, SignalResume, func(s store.Status) bool { return s == store.StatusPaused }, orchestrator.ErrBadState)
}

func (m *Manager) signal(ctx context.Context, id uuid.UUID, name string, allowed func(store.Status) bool, refused error) (store.Run, error) {
	run, err := m.store.GetRun(ctx, id)
	if err != nil {
		return store.Run{}, err
	}
	if !allowed(run.Status) {
		return run, refused
	}
	err = m.client.SignalWorkflow(ctx, WorkflowID(id), "", name, nil)
	var notFound *serviceerror.NotFound
	if errors.As(err, &notFound) {
		// The workflow has finished (or never existed, for a run from before Plan 05).
		return run, orchestrator.ErrRunEnded
	}
	if err != nil {
		return store.Run{}, fmt.Errorf("signal %s: %w", name, err)
	}
	return run, nil
}
