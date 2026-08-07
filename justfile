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

# Apply database migrations (DATABASE_URL or GOOSE_DBSTRING must be set)
migrate *ARGS='up':
    mise exec -- goose {{ARGS}}

# Remove build artifacts
clean:
    rm -rf bin
