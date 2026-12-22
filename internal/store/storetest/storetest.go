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
		team, err := s.CreateTeam(ctx, "team-"+uuid.NewString()[:8])
		if err != nil {
			t.Fatal(err)
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		r := store.Run{
			ID: uuid.New(), ScenarioID: scID, ScenarioSlug: sc.Slug, TeamID: team.ID,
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
		expires := started.Add(time.Hour)
		got.Status, got.StartedAt, got.ExpiresAt = store.StatusRunning, &started, &expires
		if err := s.UpdateRun(ctx, got); err != nil {
			t.Fatal(err)
		}
		got, _ = s.GetRun(ctx, r.ID)
		if got.Status != store.StatusRunning || got.StartedAt == nil || !got.StartedAt.Equal(started) ||
			got.ExpiresAt == nil || !got.ExpiresAt.Equal(expires) {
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

	t.Run("users", func(t *testing.T) {
		name := "user-" + uuid.NewString()[:8]
		placeholder, err := s.EnsureUser(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		again, err := s.EnsureUser(ctx, name)
		if err != nil || again.ID != placeholder.ID {
			t.Fatalf("EnsureUser twice = %v %v", again, err)
		}
		// The first login with that username claims the placeholder.
		sub := uuid.NewString()
		u, err := s.UpsertUser(ctx, store.User{Subject: sub, Username: name, Email: name + "@example.com", Role: store.RoleTrainee})
		if err != nil || u.ID != placeholder.ID || u.Role != store.RoleTrainee || u.Email != name+"@example.com" {
			t.Fatalf("claim = %+v %v", u, err)
		}
		// Later logins match on the subject, even after a rename.
		u2, err := s.UpsertUser(ctx, store.User{Subject: sub, Username: name + "-x", Role: store.RoleInstructor})
		if err != nil || u2.ID != placeholder.ID || u2.Username != name+"-x" || u2.Role != store.RoleInstructor {
			t.Fatalf("re-login = %+v %v", u2, err)
		}
		// A different subject cannot take a username that already logged in.
		if _, err := s.UpsertUser(ctx, store.User{Subject: uuid.NewString(), Username: name + "-x"}); !errors.Is(err, store.ErrConflict) {
			t.Fatalf("username takeover err = %v", err)
		}
		users, err := s.ListUsers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, x := range users {
			found = found || x.ID == u.ID
		}
		if !found {
			t.Fatal("ListUsers missing user")
		}
	})

	t.Run("teams", func(t *testing.T) {
		name := "red-" + uuid.NewString()[:8]
		team, err := s.CreateTeam(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := s.CreateTeam(ctx, name); !errors.Is(err, store.ErrConflict) {
			t.Fatalf("duplicate team err = %v", err)
		}
		u, _ := s.EnsureUser(ctx, "member-"+uuid.NewString()[:8])
		if err := s.AddTeamMember(ctx, team.ID, u.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.AddTeamMember(ctx, team.ID, u.ID); err != nil {
			t.Fatalf("adding twice: %v", err)
		}
		if err := s.AddTeamMember(ctx, uuid.New(), u.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("missing team err = %v", err)
		}
		got, err := s.GetTeam(ctx, team.ID)
		if err != nil || len(got.Members) != 1 || got.Members[0].ID != u.ID {
			t.Fatalf("GetTeam = %+v %v", got, err)
		}
		teams, err := s.UserTeams(ctx, u.ID)
		if err != nil || len(teams) != 1 || teams[0] != team.ID {
			t.Fatalf("UserTeams = %v %v", teams, err)
		}
		all, err := s.ListTeams(ctx)
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, x := range all {
			found = found || (x.ID == team.ID && len(x.Members) == 1)
		}
		if !found {
			t.Fatal("ListTeams missing team or its member")
		}
		if err := s.RemoveTeamMember(ctx, team.ID, u.ID); err != nil {
			t.Fatal(err)
		}
		if err := s.RemoveTeamMember(ctx, team.ID, u.ID); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("second remove err = %v", err)
		}
		if _, err := s.GetTeam(ctx, uuid.New()); !errors.Is(err, store.ErrNotFound) {
			t.Fatalf("missing team err = %v", err)
		}
	})
}
