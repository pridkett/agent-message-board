// Package migrations embeds the goose SQL schema migrations so the server
// binary can self-migrate (ADR 0005 D7). The .sql files in this directory are
// the authoritative schema; they are applied either via the embedded FS
// (internal/store.Migrate) or the goose CLI pinned in mise.toml.
package migrations

import "embed"

// FS contains every numbered goose migration in this directory.
//
//go:embed *.sql
var FS embed.FS
