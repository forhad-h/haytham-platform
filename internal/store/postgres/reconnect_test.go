package postgres

import (
	"context"
	"testing"
	"time"
)

// TestStoreSurvivesConnectionDrop is a Postgres failure drill: it forcibly terminates the pool's backend
// connections (as a database failover or a network blip would) and checks the store keeps working — the
// pool reconnects transparently, nothing panics, and data written before the drop is still readable. It
// runs only when HAYTHAM_TEST_DATABASE_URL is set (CI).
func TestStoreSurvivesConnectionDrop(t *testing.T) {
	s := open(t)
	ctx := context.Background()

	// Baseline: a write and a read work.
	before, err := s.EnsureUser(ctx, "drill-before")
	if err != nil {
		t.Fatalf("baseline EnsureUser: %v", err)
	}

	// Warm the pool with a few connections, then kill every backend on this database except the one
	// running the kill itself, so the pool's conns are dropped underneath it.
	for i := 0; i < 3; i++ {
		if _, err := s.pool.Exec(ctx, "SELECT 1"); err != nil {
			t.Fatalf("warm pool: %v", err)
		}
	}
	if _, err := s.pool.Exec(ctx,
		"SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid()",
	); err != nil {
		// The terminate itself may ride a connection that gets killed; that is the drop we are testing.
		t.Logf("terminate backends returned %v (expected if its own conn was dropped)", err)
	}

	// The store must recover on its own. A single call may hit a just-killed pooled connection, so allow
	// a few attempts; failing them all would mean the pool does not reconnect.
	if err := retry(t, 5, func() error {
		_, e := s.EnsureUser(ctx, "drill-after")
		return e
	}); err != nil {
		t.Fatalf("store did not recover after connection drop: %v", err)
	}

	// Data from before the drop is still there.
	var found bool
	if err := retry(t, 5, func() error {
		users, e := s.ListUsers(ctx)
		if e != nil {
			return e
		}
		found = false
		for _, u := range users {
			if u.ID == before.ID {
				found = true
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("read after recovery: %v", err)
	}
	if !found {
		t.Fatal("user written before the connection drop was lost")
	}
}

func retry(t *testing.T, attempts int, fn func() error) error {
	t.Helper()
	var err error
	for i := 0; i < attempts; i++ {
		if err = fn(); err == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return err
}
