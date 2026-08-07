package store

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/wagstrom/agent-message-board/migrations"
)

// Migrate applies all pending goose migrations from the embedded migrations
// filesystem (ADR 0005 D7: the server binary self-migrates). It is safe to
// call on every startup: an up-to-date schema is a no-op.
func Migrate(ctx context.Context, s *Store) error {
	provider, err := goose.NewProvider(goose.DialectPostgres, stdlib.OpenDBFromPool(s.Pool), migrations.FS)
	if err != nil {
		return fmt.Errorf("store: create migration provider: %w", err)
	}
	defer func() { _ = provider.Close() }()

	if _, err := provider.Up(ctx); err != nil && !errors.Is(err, goose.ErrNoMigrations) {
		return fmt.Errorf("store: apply migrations: %w", err)
	}
	return nil
}
