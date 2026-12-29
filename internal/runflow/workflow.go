// Package runflow is the durable run lifecycle (Plan 05): one Temporal workflow per run provisions the
// range, keeps it until it is torn down, expires or is paused and resumed, and records every status
// change in the store. Because Temporal keeps the workflow's state, an orchestrator restart picks every
// run up where it was.
package runflow

import (
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/forhad-h/haytham-platform/internal/store"
)

// Names shared by the workflow, its worker and its clients.
const (
	TaskQueue      = "haytham-runs"
	SignalTeardown = "teardown"
	SignalPause    = "pause"
	SignalResume   = "resume"
	QueryState     = "state"
)

// WorkflowID is the ID of a run's workflow.
func WorkflowID(run uuid.UUID) string { return "run-" + run.String() }

// Input starts a run's workflow.
type Input struct {
	RunID        uuid.UUID
	Scenario     string
	TeamID       uuid.UUID
	Namespace    string
	TTL          time.Duration // how long the range lives once running
	ReadyTimeout time.Duration // how long hosts may take to become ready
}

// StatusUpdate is one change to a run's row. Times come from workflow.Now so replays agree.
type StatusUpdate struct {
	RunID     uuid.UUID
	Status    store.Status
	Reason    string
	StartedAt *time.Time
	EndedAt   *time.Time
	ExpiresAt *time.Time
	// OnlyFrom, when set, applies the update only if the run is currently in this status.
	OnlyFrom store.Status
	// ProvisionOutcome ("ok" or "error"), when set, records ProvisionSeconds into the provisioning-
	// duration metric as this transition is applied (Plan 14). Empty records nothing.
	ProvisionOutcome string
	ProvisionSeconds float64
}

var activities *Activities // method values name the activities; the instance is the worker's

// RunWorkflow is a run's whole life. It returns the run's final status.
func RunWorkflow(ctx workflow.Context, in Input) (store.Status, error) {
	log := workflow.GetLogger(ctx)
	state := store.StatusPending
	if err := workflow.SetQueryHandler(ctx, QueryState, func() (store.Status, error) { return state, nil }); err != nil {
		return "", err
	}
	teardownCh := workflow.GetSignalChannel(ctx, SignalTeardown)
	pauseCh := workflow.GetSignalChannel(ctx, SignalPause)
	resumeCh := workflow.GetSignalChannel(ctx, SignalResume)

	set := func(u StatusUpdate) error {
		u.RunID = in.RunID
		return workflow.ExecuteActivity(quickOptions(ctx), activities.SetStatus, u).Get(ctx, nil)
	}
	teardown := func(status store.Status, reason string) (store.Status, error) {
		// A new disconnected context, so a teardown still runs if the workflow was cancelled.
		dctx, _ := workflow.NewDisconnectedContext(ctx)
		if err := workflow.ExecuteActivity(teardownOptions(dctx), activities.Teardown, in).Get(dctx, nil); err != nil {
			return "", fmt.Errorf("teardown: %w", err)
		}
		now := workflow.Now(ctx)
		if err := workflow.ExecuteActivity(quickOptions(dctx), activities.SetStatus,
			StatusUpdate{RunID: in.RunID, Status: status, Reason: reason, EndedAt: &now}).Get(dctx, nil); err != nil {
			return "", err
		}
		state = status
		log.Info("run ended", "status", status, "reason", reason)
		return status, nil
	}

	// Phase 1: provision, unless a teardown arrives first.
	provStart := workflow.Now(ctx)
	provSeconds := func() float64 { return workflow.Now(ctx).Sub(provStart).Seconds() }
	provCtx, cancelProv := workflow.WithCancel(ctx)
	provDone, settle := workflow.NewFuture(ctx)
	workflow.Go(ctx, func(gctx workflow.Context) {
		// Activities are scheduled on provCtx so a teardown can cancel them; this coroutine blocks on gctx.
		err := workflow.ExecuteActivity(provisionOptions(provCtx), activities.Provision, in).Get(gctx, nil)
		if err == nil {
			err = workflow.ExecuteActivity(readyOptions(provCtx, in.ReadyTimeout), activities.WaitReady, in).Get(gctx, nil)
		}
		settle.Set(nil, err)
	})
	var provErr error
	stopped := false
	sel := workflow.NewSelector(ctx)
	sel.AddFuture(provDone, func(f workflow.Future) { provErr = f.Get(ctx, nil) })
	sel.AddReceive(teardownCh, func(c workflow.ReceiveChannel, _ bool) { c.Receive(ctx, nil); stopped = true })
	sel.Select(ctx)
	if stopped {
		cancelProv()
		_ = provDone.Get(ctx, nil) // wait so nothing is created after the namespace is gone
		return teardown(store.StatusCompleted, "")
	}
	if provErr != nil {
		reason := "range did not become ready: " + rootMessage(provErr)
		now := workflow.Now(ctx)
		if err := set(StatusUpdate{Status: store.StatusFailed, Reason: reason, EndedAt: &now, OnlyFrom: store.StatusPending,
			ProvisionOutcome: "error", ProvisionSeconds: provSeconds()}); err != nil {
			return "", err
		}
		state = store.StatusFailed
		// Leftovers stay for inspection until an instructor tears the run down, or for at most its TTL.
		_, _ = workflow.AwaitWithTimeout(ctx, in.TTL, func() bool { return teardownCh.ReceiveAsync(nil) })
		return teardown(store.StatusFailed, reason)
	}

	// Phase 2: running until teardown or expiry; pause and resume in between.
	started := workflow.Now(ctx)
	expires := started.Add(in.TTL)
	if err := set(StatusUpdate{Status: store.StatusRunning, StartedAt: &started, ExpiresAt: &expires,
		ProvisionOutcome: "ok", ProvisionSeconds: provSeconds()}); err != nil {
		return "", err
	}
	state = store.StatusRunning
	expiry := workflow.NewTimer(ctx, in.TTL)
	for {
		var expired, stop bool
		sel := workflow.NewSelector(ctx)
		sel.AddFuture(expiry, func(workflow.Future) { expired = true })
		sel.AddReceive(teardownCh, func(c workflow.ReceiveChannel, _ bool) { c.Receive(ctx, nil); stop = true })
		sel.AddReceive(pauseCh, func(c workflow.ReceiveChannel, _ bool) {
			c.Receive(ctx, nil)
			if state != store.StatusRunning {
				return
			}
			if err := workflow.ExecuteActivity(quickOptions(ctx), activities.Scale, in, int32(0)).Get(ctx, nil); err != nil {
				log.Error("pause", "err", err)
				return
			}
			if set(StatusUpdate{Status: store.StatusPaused, StartedAt: &started, ExpiresAt: &expires}) == nil {
				state = store.StatusPaused
			}
		})
		sel.AddReceive(resumeCh, func(c workflow.ReceiveChannel, _ bool) {
			c.Receive(ctx, nil)
			if state != store.StatusPaused {
				return
			}
			err := workflow.ExecuteActivity(quickOptions(ctx), activities.Scale, in, int32(1)).Get(ctx, nil)
			if err == nil {
				err = workflow.ExecuteActivity(readyOptions(ctx, in.ReadyTimeout), activities.WaitReady, in).Get(ctx, nil)
			}
			if err != nil {
				log.Error("resume", "err", err)
				return
			}
			if set(StatusUpdate{Status: store.StatusRunning, StartedAt: &started, ExpiresAt: &expires}) == nil {
				state = store.StatusRunning
			}
		})
		sel.Select(ctx)
		switch {
		case stop:
			return teardown(store.StatusCompleted, "")
		case expired:
			return teardown(store.StatusCompleted, fmt.Sprintf("expired after %s", in.TTL))
		}
	}
}

func rootMessage(err error) string {
	var app *temporal.ApplicationError
	if errors.As(err, &app) {
		return app.Error()
	}
	var timeout *temporal.TimeoutError
	if errors.As(err, &timeout) {
		return "timed out"
	}
	return err.Error()
}

func quickOptions(ctx workflow.Context) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout:    time.Minute,
		ScheduleToCloseTimeout: 10 * time.Minute,
		RetryPolicy:            &temporal.RetryPolicy{InitialInterval: time.Second, MaximumInterval: 30 * time.Second},
	})
}

func provisionOptions(ctx workflow.Context) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout:    time.Minute,
		ScheduleToCloseTimeout: 5 * time.Minute,
		RetryPolicy: &temporal.RetryPolicy{
			InitialInterval: time.Second, MaximumInterval: 20 * time.Second,
			NonRetryableErrorTypes: []string{errUnknownScenario},
		},
	})
}

// readyOptions heartbeats so that a worker that dies mid-wait (an orchestrator restart) is noticed within
// 20 seconds and the wait resumes on the next worker, inside the same overall deadline.
func readyOptions(ctx workflow.Context, ready time.Duration) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout:    ready,
		ScheduleToCloseTimeout: ready,
		HeartbeatTimeout:       20 * time.Second,
		RetryPolicy:            &temporal.RetryPolicy{InitialInterval: time.Second, MaximumInterval: 10 * time.Second},
	})
}

func teardownOptions(ctx workflow.Context) workflow.Context {
	return workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
		StartToCloseTimeout:    10 * time.Minute,
		ScheduleToCloseTimeout: time.Hour,
		HeartbeatTimeout:       time.Minute,
		RetryPolicy:            &temporal.RetryPolicy{InitialInterval: 2 * time.Second, MaximumInterval: time.Minute},
	})
}
