//go:build integration

package store_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/pridkett/agent-message-board/internal/store"
)

func testStore(t *testing.T) *store.Store {
	t.Helper()

	dbURL := os.Getenv("COORD_TEST_DATABASE_URL")
	if dbURL == "" {
		t.Skip("COORD_TEST_DATABASE_URL is not set")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)

	s, err := store.Connect(ctx, store.Config{DatabaseURL: dbURL})
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(s.Close)

	if err := store.Migrate(ctx, s); err != nil {
		t.Fatalf("migrate test database: %v", err)
	}
	cleanupDatabase(t, s)
	t.Cleanup(func() { cleanupDatabase(t, s) })

	return s
}

func cleanupDatabase(t *testing.T, s *store.Store) {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	_, err := s.Pool.Exec(ctx, `
		TRUNCATE
			idempotency_keys,
			curation_grants,
			archive_events,
			watches,
			artifacts,
			post_quotes,
			post_stars,
			posts,
			task_events,
			tasks,
			agents,
			projects,
			users
		RESTART IDENTITY
	`)
	if err != nil {
		t.Fatalf("clean test database: %v", err)
	}
}
