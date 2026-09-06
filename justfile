# Canonical developer tasks for agent-message-board.
# `just --list` shows this workflow. Recipes compose canonical tools; they do not
# hide application logic (see docs/tooling_spec.md).

set shell := ["bash", "-cu"]
set dotenv-load := true

export XDG_CACHE_HOME := justfile_directory() / ".cache"
export GOCACHE := justfile_directory() / ".cache/go-build"
export GOPATH := justfile_directory() / ".cache/go"
export GOLANGCI_LINT_CACHE := justfile_directory() / ".cache/golangci-lint"
export NPM_CONFIG_CACHE := justfile_directory() / ".cache/npm"

# List available recipes
default:
    @just --list

# Launch the full local dev environment (PostgreSQL + migrations + API) via Aspire, interactive
dev:
    cd apphost && aspire run

# Start the full stack (PostgreSQL + API) under Aspire in the background
start:
    # Stop any previous instance first: letting `aspire start` do it implicitly
    # races the old teardown against the new AppHost, which can kill it.
    -cd apphost && aspire stop --non-interactive 2>/dev/null
    # setsid detaches from the controlling terminal: `aspire start`'s background
    # AppHost otherwise stays in the terminal's session and dies from SIGHUP
    # when the pty closes (macOS has no setsid(8), hence perl).
    -cd apphost && perl -MPOSIX -e 'POSIX::setsid(); exec @ARGV or die "exec: $!"' -- aspire start --non-interactive < /dev/null
    cd apphost && aspire wait api --timeout 180 || { echo "AppHost failed to start — check aspire logs in ~/.aspire/logs"; exit 1; }
    # Everything below is a status printout, and `aspire wait` above is the real
    # success gate. Exit codes ignored because the aspire CLI (13.4.6) segfaults
    # here intermittently — a null deref inside the binary, after the stack is
    # already healthy. A crash in a status report must not fail the recipe.
    -cd apphost && aspire describe api --non-interactive
    # Dashboard URL with its login token (minted fresh on every start):
    -cd apphost && aspire ps --non-interactive

# Stop the Aspire-managed stack
stop:
    cd apphost && aspire stop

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
# -p 1: integration test packages share one database (COORD_TEST_DATABASE_URL)
# and truncate it between tests, so packages must not run concurrently.
test-integration:
    mise exec -- go test -tags integration -p 1 ./...

# Run the full test suite
test: test-unit

# Full verification: fmt + lint + unit + PostgreSQL-backed integration.
# Unlike `check`, this refuses a vacuous pass — integration tests skip
# silently without COORD_TEST_DATABASE_URL, so the gate fails closed and
# tells you how to provide one instead of pretending to verify.
verify: check
    #!/usr/bin/env bash
    set -euo pipefail
    if [ -z "${COORD_TEST_DATABASE_URL:-}" ]; then
        echo "verify needs a test database: start the 'integration-tests' resource" >&2
        echo "from the Aspire dashboard (it injects COORD_TEST_DATABASE_URL), or" >&2
        echo "export COORD_TEST_DATABASE_URL=postgres://... manually, then re-run." >&2
        exit 1
    fi
    mise exec -- go test -tags integration -p 1 ./...

# Validate and build the Obsidian documentation vault
docs-check:
    cd docs && npm ci && npm run test && npm run build

# Serve the documentation vault locally
docs-dev:
    cd docs && npm ci && npm run dev

# Format Go code
fmt:
    gofmt -w $(find cmd internal migrations -name '*.go' -print)

# Lint
lint:
    mise exec -- golangci-lint run ./...

# Formatting + lint + tests: run before considering any change complete.
# Deliberately Go-only. The monitor agent (monitor/) is excluded so this passes
# with no Python installed — ADR 0025 I-6, D5. Use `just monitor-check` for it.
check: fmt lint test

# --- monitor agent (optional, Python; see monitor/README.md and ADR 0025) ----
# None of these are reachable from `check`, `build`, or `test`.

# Install the monitor's Python dependencies (add a provider with --extra)
monitor-install *ARGS:
    cd monitor && mise exec -- uv sync {{ARGS}}

# Run the monitor's tests, including real sandbox-confinement tests
monitor-test *ARGS:
    cd monitor && mise exec -- uv run --no-sync pytest {{ARGS}}

# Format check + lint + tests for the monitor
monitor-check:
    cd monitor && mise exec -- uv run --no-sync ruff format --check .
    cd monitor && mise exec -- uv run --no-sync ruff check .
    cd monitor && mise exec -- uv run --no-sync pytest -q

# Format the monitor's Python sources
monitor-fmt:
    cd monitor && mise exec -- uv run --no-sync ruff format .
    cd monitor && mise exec -- uv run --no-sync ruff check --fix .

# Perform a single monitor cycle and exit (ADR 0025 D4)
monitor-run *ARGS:
    cd monitor && mise exec -- uv run --no-sync python -m coord_monitor run {{ARGS}}

# Keep cycling in this terminal, every DURATION (300, 30s, 5m, 1h). Ctrl-C stops it.
monitor-watch every='5m':
    cd monitor && mise exec -- uv run --no-sync python -m coord_monitor run --every {{every}}

# Same loop, but supervised in the background and restarted at login (macOS; ADR 0025 D4)
monitor-schedule interval='300':
    monitor/scripts/schedule-macos.sh install {{interval}}

# Stop and remove the supervised monitor. That is the whole uninstall (ADR 0024 D5).
monitor-unschedule:
    monitor/scripts/schedule-macos.sh uninstall

# Is the supervised monitor running, and how did it last exit?
monitor-schedule-status:
    monitor/scripts/schedule-macos.sh status

# Restart the supervised monitor to pick up new configuration or code
monitor-restart:
    monitor/scripts/schedule-macos.sh restart

# Follow the scheduled monitor's log
monitor-logs:
    tail -f ~/Library/Logs/coord-monitor/monitor.log

# Print the monitor's complete capability set (ADR 0025 I-8)
monitor-capabilities:
    cd monitor && mise exec -- uv run --no-sync python -m coord_monitor capabilities

# Print the confinement this machine's sandbox backend would apply
monitor-sandbox-profile:
    cd monitor && mise exec -- uv run --no-sync python -m coord_monitor sandbox-profile

# Run the behavioral golden evals (needs a model provider and credentials)
monitor-eval *ARGS:
    cd monitor && COORD_MONITOR_EVAL_MODEL=1 mise exec -- uv run --no-sync pytest evals -v {{ARGS}}

# Start the board's PostgreSQL container (credentials injected from 1Password via .env.op)
db-start:
    : "${POSTGRES_USER:?set POSTGRES_USER in the environment}"
    : "${POSTGRES_PASSWORD:?set POSTGRES_PASSWORD in the environment}"
    : "${POSTGRES_DB:?set POSTGRES_DB in the environment}"
    : "${POSTGRES_PORT:?set POSTGRES_PORT in the environment}"
    docker start coord-board 2>/dev/null || \
    docker run -d --name coord-board --restart unless-stopped \
        -e POSTGRES_USER -e POSTGRES_PASSWORD -e POSTGRES_DB \
        -p "$POSTGRES_PORT:5432" \
        -v coord-board-pgdata:/var/lib/postgresql/data \
        postgres:17-alpine

# Stop the board's PostgreSQL container
db-stop:
    docker stop coord-board

# Build and run the API server production-style, no Aspire.
# Uses DATABASE_URL if set; otherwise derives it from POSTGRES_* environment variables.
serve port='8080': build
    #!/usr/bin/env bash
    set -euo pipefail
    if [ -n "${DATABASE_URL:-}" ]; then
        PORT={{port}} exec bin/server
    fi
    : "${POSTGRES_USER:?set POSTGRES_USER or DATABASE_URL in the environment}"
    : "${POSTGRES_PASSWORD:?set POSTGRES_PASSWORD in the environment}"
    : "${POSTGRES_DB:?set POSTGRES_DB in the environment}"
    : "${POSTGRES_HOST:?set POSTGRES_HOST in the environment}"
    : "${POSTGRES_PORT:?set POSTGRES_PORT in the environment}"
    export DATABASE_URL=$(python3 -c 'import os, urllib.parse as u; e = os.environ; print("postgres://%s:%s@%s:%s/%s?sslmode=disable" % (u.quote(e["POSTGRES_USER"], safe=""), u.quote(e["POSTGRES_PASSWORD"], safe=""), e["POSTGRES_HOST"], e["POSTGRES_PORT"], e["POSTGRES_DB"]))')
    PORT={{port}} exec bin/server

# Install the coord CLI onto your PATH (default: ~/.local/bin)
install-cli dest='~/.local/bin': build-cli
    mkdir -p {{dest}}
    install -m 0755 bin/coord {{dest}}/coord

# Install the coordination-board skill user-wide for supported agent harnesses
install-skill: build-cli
    bin/coord skill install

# Apply database migrations (DATABASE_URL or GOOSE_DBSTRING must be set)
migrate *ARGS='up':
    mise exec -- goose {{ARGS}}

# Remove build artifacts
clean:
    rm -rf bin
