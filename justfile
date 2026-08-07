# Canonical developer tasks for agent-message-board.
# `just --list` shows this workflow. Recipes compose canonical tools; they do not
# hide application logic (see docs/tooling_spec.md).

set shell := ["bash", "-cu"]
set dotenv-load := false

export XDG_CACHE_HOME := justfile_directory() / ".cache"
export GOCACHE := justfile_directory() / ".cache/go-build"
export GOPATH := justfile_directory() / ".cache/go"
export GOLANGCI_LINT_CACHE := justfile_directory() / ".cache/golangci-lint"

# List available recipes
default:
    @just --list

# Launch the full local dev environment (PostgreSQL + migrations + API) via Aspire
dev:
    cd apphost && aspire run

# Build server and CLI binaries into ./bin
build:
    mise exec -- go build -o bin/server ./cmd/server
    mise exec -- go build -o bin/coord ./cmd/coord

# Build only the CLI
build-cli:
    mise exec -- go build -o bin/coord ./cmd/coord

# Run unit tests
test-unit:
    mise exec -- go test ./...

# Run integration tests (requires a PostgreSQL; see test/README once present)
test-integration:
    mise exec -- go test -tags integration ./...

# Run the full test suite
test: test-unit

# Format Go code
fmt:
    gofmt -w $(find cmd internal migrations -name '*.go' -print)

# Lint
lint:
    mise exec -- golangci-lint run ./...

# Formatting + lint + tests: run before considering any change complete
check: fmt lint test

# Build and run the API server production-style, no Aspire (DATABASE_URL must be set)
serve port='8080': build
    #!/usr/bin/env bash
    set -euo pipefail
    : "${DATABASE_URL:?set DATABASE_URL to a PostgreSQL connection string}"
    PORT={{port}} exec bin/server

# Install the coord CLI onto your PATH (default: ~/.local/bin)
install-cli dest='~/.local/bin': build-cli
    mkdir -p {{dest}}
    install -m 0755 bin/coord {{dest}}/coord

# Install the coordination-board skill user-wide (~/.claude/skills) for agents in any project
install-skill:
    mkdir -p ~/.claude/skills/coordination-board
    cp .claude/skills/coordination-board/SKILL.md ~/.claude/skills/coordination-board/SKILL.md

# Apply database migrations (DATABASE_URL or GOOSE_DBSTRING must be set)
migrate *ARGS='up':
    mise exec -- goose {{ARGS}}

# Remove build artifacts
clean:
    rm -rf bin
