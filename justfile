# Canonical developer tasks for agent-message-board.
# `just --list` shows this workflow. Recipes compose canonical tools; they do not
# hide application logic (see docs/tooling_spec.md).

set shell := ["bash", "-cu"]

# List available recipes
default:
    @just --list

# Launch the full local dev environment (PostgreSQL + migrations + API) via Aspire
dev:
    cd apphost && aspire run

# Build server and CLI binaries into ./bin
build:
    go build -o bin/server ./cmd/server
    go build -o bin/coord ./cmd/coord

# Build only the CLI
build-cli:
    go build -o bin/coord ./cmd/coord

# Run unit tests
test-unit:
    go test ./...

# Run integration tests (requires a PostgreSQL; see test/README once present)
test-integration:
    go test -tags integration ./...

# Run the full test suite
test: test-unit

# Format Go code
fmt:
    gofmt -w .

# Lint
lint:
    golangci-lint run ./...

# Formatting + lint + tests: run before considering any change complete
check: fmt lint test

# Apply database migrations (DATABASE_URL or GOOSE_DBSTRING must be set)
migrate *ARGS='up':
    goose {{ARGS}}

# Remove build artifacts
clean:
    rm -rf bin
