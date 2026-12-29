package runflow

import (
	"context"
	"fmt"
	"time"

	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/forhad-h/haytham-platform/internal/rangeprov"
	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
)

const errUnknownScenario = "UnknownScenario"

// Ranges is what the activities need from rangeprov.Provisioner.
type Ranges interface {
	Provision(ctx context.Context, t rangeprov.Target, sc scenario.Scenario) (string, error)
	WaitReady(ctx context.Context, ns string, sc scenario.Scenario) error
	Teardown(ctx context.Context, ns string) error
	Scale(ctx context.Context, ns string, replicas int32) error
}

// Activities are the side effects of a run's workflow. Each one is safe to repeat.
type Activities struct {
	Store   store.Store
	Ranges  Ranges
	Catalog scenario.Catalog
	// Metrics, when set, records a provisioning duration (seconds, outcome) into platform metrics. Nil
	// disables it. The workflow measures the duration with its own deterministic clock (Plan 14).
	Metrics func(seconds float64, ok bool)
}

// ProvisionMetric is the duration of one range provisioning, as the workflow measured it.
type ProvisionMetric struct {
	Seconds float64 `json:"seconds"`
	OK      bool    `json:"ok"`
}

// RecordProvision records a provisioning duration. It is best-effort: with no metrics sink it is a no-op,
// and it never fails the workflow.
func (a *Activities) RecordProvision(_ context.Context, m ProvisionMetric) error {
	if a.Metrics != nil {
		a.Metrics(m.Seconds, m.OK)
	}
	return nil
}

func (a *Activities) scenario(name string) (scenario.Scenario, error) {
	sc, ok := a.Catalog[name]
	if !ok {
		return sc, temporal.NewNonRetryableApplicationError("unknown scenario "+name, errUnknownScenario, nil)
	}
	return sc, nil
}

// Provision creates the range. Objects that exist already are left alone.
func (a *Activities) Provision(ctx context.Context, in Input) error {
	sc, err := a.scenario(in.Scenario)
	if err != nil {
		return err
	}
	_, err = a.Ranges.Provision(ctx, rangeprov.Target{RunID: in.RunID, TeamID: in.TeamID}, sc)
	return err
}

// WaitReady blocks until every host is ready, heartbeating so a lost worker is noticed.
func (a *Activities) WaitReady(ctx context.Context, in Input) error {
	sc, err := a.scenario(in.Scenario)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		t := time.NewTicker(5 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				activity.RecordHeartbeat(ctx)
			}
		}
	}()
	return a.Ranges.WaitReady(ctx, in.Namespace, sc)
}

// Teardown deletes the range namespace and waits until it is gone.
func (a *Activities) Teardown(ctx context.Context, in Input) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		t := time.NewTicker(10 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				activity.RecordHeartbeat(ctx)
			}
		}
	}()
	return a.Ranges.Teardown(ctx, in.Namespace)
}

// Scale sets every host of the range to replicas (pause and resume).
func (a *Activities) Scale(ctx context.Context, in Input, replicas int32) error {
	return a.Ranges.Scale(ctx, in.Namespace, replicas)
}

// SetStatus writes a status change to the run's row.
func (a *Activities) SetStatus(ctx context.Context, u StatusUpdate) error {
	r, err := a.Store.GetRun(ctx, u.RunID)
	if err != nil {
		return fmt.Errorf("load run: %w", err)
	}
	if u.OnlyFrom != "" && r.Status != u.OnlyFrom {
		return nil
	}
	r.Status, r.StatusReason = u.Status, u.Reason
	if u.StartedAt != nil {
		r.StartedAt = u.StartedAt
	}
	if u.EndedAt != nil {
		r.EndedAt = u.EndedAt
	}
	if u.ExpiresAt != nil {
		r.ExpiresAt = u.ExpiresAt
	}
	return a.Store.UpdateRun(ctx, r)
}
