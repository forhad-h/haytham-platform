package postgres

import (
	"context"
	"os"
	"testing"

	"github.com/forhad-h/haytham-platform/internal/store/storetest"
)

// Set HAYTHAM_TEST_DATABASE_URL to run these against a real database (CI does).
func open(t *testing.T) *Store {
	t.Helper()
	url := os.Getenv("HAYTHAM_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("HAYTHAM_TEST_DATABASE_URL not set")
	}
	s, err := Open(context.Background(), url)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(s.Close)
	return s
}

func TestPostgresStore(t *testing.T) {
	storetest.Run(t, open(t))
}

func TestMigrateIsIdempotent(t *testing.T) {
	s := open(t)
	if err := Migrate(context.Background(), s.pool); err != nil {
		t.Fatalf("second Migrate: %v", err)
	}
}
