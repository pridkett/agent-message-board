// Package store provides the PostgreSQL access layer: a pgx/v5 connection
// pool wrapper and embedded-migration support (ADR 0005). Repositories and
// queries are built on top of this in later phases.
package store

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/exaring/otelpgx"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Environment variables consulted by ConfigFromEnv, in order of precedence.
const (
	// EnvDatabaseURL is the conventional connection-string variable.
	EnvDatabaseURL = "DATABASE_URL"
	// EnvAspireConnectionString is the Aspire-injected connection string for
	// the "coord" database resource (docs/tooling_spec.md).
	EnvAspireConnectionString = "ConnectionStrings__coord"
)

// Config holds the store configuration.
type Config struct {
	// DatabaseURL is a pgx-parseable connection string (URL or key=value form).
	DatabaseURL string
}

// ConfigFromEnv resolves the connection string from DATABASE_URL, falling
// back to the Aspire-convention ConnectionStrings__coord. Aspire may inject
// either a URI or a .NET-style "Key=Value;Key=Value" string; the latter is
// normalized to pgx keyword/value form.
func ConfigFromEnv() (Config, error) {
	if v := os.Getenv(EnvDatabaseURL); v != "" {
		return Config{DatabaseURL: v}, nil
	}
	if v := os.Getenv(EnvAspireConnectionString); v != "" {
		return Config{DatabaseURL: normalizeConnString(v)}, nil
	}
	return Config{}, fmt.Errorf("store: no database connection string: set %s or %s",
		EnvDatabaseURL, EnvAspireConnectionString)
}

// normalizeConnString converts a .NET-style semicolon-delimited connection
// string ("Host=x;Port=5432;Username=u;...") into pgx keyword/value form.
// Strings that are not semicolon-delimited (postgres:// URLs, already-valid
// keyword/value strings) are returned unchanged.
func normalizeConnString(s string) string {
	if !strings.Contains(s, ";") {
		return s
	}
	// Map .NET connection-string keys to libpq keywords.
	keyMap := map[string]string{
		"host":     "host",
		"server":   "host",
		"port":     "port",
		"username": "user",
		"user id":  "user",
		"userid":   "user",
		"user":     "user",
		"password": "password",
		"database": "dbname",
		"dbname":   "dbname",
		"ssl mode": "sslmode",
		"sslmode":  "sslmode",
	}
	var parts []string
	for _, kv := range strings.Split(s, ";") {
		kv = strings.TrimSpace(kv)
		if kv == "" {
			continue
		}
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			continue
		}
		key := strings.ToLower(strings.TrimSpace(k))
		if mapped, found := keyMap[key]; found {
			key = mapped
		}
		val := strings.TrimSpace(v)
		if strings.ContainsAny(val, " '\\") {
			val = "'" + strings.ReplaceAll(strings.ReplaceAll(val, `\`, `\\`), `'`, `\'`) + "'"
		}
		parts = append(parts, key+"="+val)
	}
	return strings.Join(parts, " ")
}

// Store wraps the pgx connection pool.
type Store struct {
	Pool *pgxpool.Pool
}

// Connect creates a connection pool from cfg and verifies connectivity with a
// ping. The caller owns the returned Store and must Close it.
func Connect(ctx context.Context, cfg Config) (*Store, error) {
	poolCfg, err := pgxpool.ParseConfig(normalizeConnString(cfg.DatabaseURL))
	if err != nil {
		return nil, fmt.Errorf("store: parse connection string: %w", err)
	}
	// ADR 0005 D6: all sessions run in UTC.
	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = map[string]string{}
	}
	poolCfg.ConnConfig.RuntimeParams["timezone"] = "UTC"

	// Query tracing + pool stats (ADR 0014 D5). Installed unconditionally:
	// against the default no-op providers this records nothing and costs
	// nothing.
	poolCfg.ConnConfig.Tracer = otelpgx.NewTracer(otelpgx.WithTrimSQLInSpanName())

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("store: create pool: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping database: %w", err)
	}
	if err := otelpgx.RecordStats(pool); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: record pool stats: %w", err)
	}
	return &Store{Pool: pool}, nil
}

// Close releases all pool resources. Safe to call once after Connect succeeds.
func (s *Store) Close() {
	if s.Pool != nil {
		s.Pool.Close()
	}
}

// Ping verifies that PostgreSQL is reachable.
func (s *Store) Ping(ctx context.Context) error {
	if s.Pool == nil {
		return fmt.Errorf("store: nil pool")
	}
	return s.Pool.Ping(ctx)
}
