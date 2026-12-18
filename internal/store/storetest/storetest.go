// Package storetest is a behaviour suite every store.Store implementation must pass.
package storetest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/forhad-h/haytham-platform/internal/scenario"
	"github.com/forhad-h/haytham-platform/internal/store"
)

// Scenario returns a valid scenario with a unique slug, so suites can share a database.
func Scenario() scenario.Scenario {
	return scenario.Scenario{
		Slug: "test-" + uuid.NewString()[:8], Name: "Test", Difficulty: "beginner", Category: "ctf",
		DurationMinutes: 30, MitreTechniques: []string{"T1190"},
		Objectives: []scenario.Objective{{ID: "a", Description: "b", Points: 10}},
		Hosts:      []scenario.Host{{Name: "web", Image: "nginx", Ports: []scenario.Port{{Name: "http", Port: 80}}}},
	}
}

// Run exercises s.
func Run(t *testing.T, s store.Store) {
	ctx := context.Background()

	t.Run("sync scenario is stable", func(t *testing.T) {
		sc := Scenario()
		id1, err := s.SyncScenario(ctx, sc)
		if err != nil {
			t.Fatal(err)
		}
		id2, err := s.SyncScenario(ctx, sc)
		if err != nil {
			t.Fatal(err)
		}
		sc.Name = "Renamed"
		id3, err := s.SyncScenario(ctx, sc)
		if err != nil {
			t.Fatal(err)
		}
		if id1 != id2 || id1 != id3 {
			t.Fatalf("scenario ids differ: %s %s %s", id1, id2, id3)
		}
	})

	t.Run("run lifecycle", func(t *testing.T) {
		sc := Scenario()
		scID, err := s.SyncScenario(ctx, sc)
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		r := store.Run{
			ID: uuid.New(), ScenarioID: scID, ScenarioSlug: sc.Slug, TeamID: uuid.New(),
			Status: store.StatusPending, CreatedAt: now, Namespace: "range-abc",
		}
		if err := s.CreateRun(ctx, r); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetRun(ctx, r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != store.StatusPending || got.ScenarioSlug != sc.Slug || got.TeamID != r.TeamID ||
			got.Namespace != "range-abc" || !got.CreatedAt.Equal(now) {
			t.Fatalf("GetRun = %+v, want %+v", got, r)
		}

		started := now.Add(time.Minute)
		got.Status, got.StartedAt = store.StatusRunning, &started
		if err := s.UpdateRun(ctx, got); err != nil {
			t.Fatal(err)
		}
		got, _ = s.GetRun(ctx, r.ID)
		if got.Status != store.StatusRunning || got.StartedAt == nil || !got.StartedAt.Equal(started) {
			t.Fatalf("after update = %+v", got)
		}

		got.Status, got.StatusReason = store.StatusFailed, "boom"
		if err := s.UpdateRun(ctx, got); err != nil {
			t.Fatal(err)
		}
		got, _ = s.GetRun(ctx, r.ID)
		if got.StatusReason != "boom" {
			t.Fatalf("status reason = %q", got.StatusReason)
		}

		runs, err := s.ListRuns(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, x := range runs {
			found = found || x.ID == r.ID
		}
		if !found {
			t.Fatalf("ListRuns missing %s", r.ID)
		}
	})

	t.Run("missing run", func(t *testing.T) {
		if _, err := s.GetRun(ctx, uuid.New()); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("GetRun err = %v", err)
		}
		if err := s.UpdateRun(ctx, store.Run{ID: uuid.New(), Status: store.StatusRunning}); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("UpdateRun err = %v", err)
		}
	})
}
