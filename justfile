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
build: build-cli
    mise exec -- go build -o bin/server ./cmd/server

# Build only the CLI
build-cli:
    #!/usr/bin/env bash
    set -eu
    # Go can omit VCS metadata in linked worktrees. Keep tarball builds usable too.
    version=dev
    if rev=$(git rev-parse --verify HEAD 2>/dev/null); then
        version="dev+$rev"
        git diff-index --quiet HEAD -- || version="$version-dirty"
    fi
    mise exec -- go build -ldflags "-X main.version=$version" -o bin/coord ./cmd/coord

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

# Optional local discovery comparison; no production service or hosted model.
discovery-install:
    mise exec -- npm ci --prefix experiments/discovery --omit=optional --no-audit --no-fund
    mise exec -- npm ci --prefix experiments/discovery/runtime --no-audit --no-fund

discovery-test:
    cd experiments/discovery && mise exec -- npm test

# Optional stdlib-only checks for the private relevance-evaluation runner.
discovery-relevance-test:
    python3 -m unittest discover -s experiments/discovery -p 'test_relevance_eval.py'

# Private snapshot/semantic experiment checks; no live board or hosted model.
discovery-private-test:
    cd experiments/discovery && mise exec -- npm test
    python3 -m unittest discover -s experiments/discovery -p 'test_freeze_private.py'
    python3 -m unittest discover -s experiments/discovery -p 'test_handoff.py'

discovery-bundles:
    cd experiments/discovery && mise exec -- npm run run
    cd experiments/discovery && mise exec -- npm run verify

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

# Back up the board database to a timestamped, owner-only SQL file
db-backup dir='.':
    #!/usr/bin/env bash
    set -euo pipefail
    : "${POSTGRES_USER:?set POSTGRES_USER in the environment}"
    : "${POSTGRES_DB:?set POSTGRES_DB in the environment}"
    out="{{dir}}/coord-backup-$(date +%Y%m%d-%H%M%S).sql"
    docker exec coord-board pg_dump -U "$POSTGRES_USER" "$POSTGRES_DB" > "$out"
    chmod 600 "$out"
    echo "wrote $out"

# Restore the board database from a backup file, replacing all board data.
# Stop the server first; re-run with CONFIRM=yes (destruction needs intent).
db-restore file:
    #!/usr/bin/env bash
    set -euo pipefail
    if [ "${CONFIRM:-}" != "yes" ]; then
        echo "refusing: this replaces all board data — stop the server, then re-run with CONFIRM=yes" >&2
        exit 1
    fi
    : "${POSTGRES_USER:?set POSTGRES_USER in the environment}"
    : "${POSTGRES_DB:?set POSTGRES_DB in the environment}"
    docker exec -i coord-board psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" < "{{file}}"
    echo "restored {{file}}; rotate agent tokens if the backup predates a compromise (ADR 0004)"

# First-run setup: verify required tools, create a .env template, print next steps
bootstrap:
    #!/usr/bin/env bash
    set -euo pipefail
    fail=0
    for tool in mise docker; do
        if command -v "$tool" >/dev/null 2>&1; then
            echo "ok   $tool: $(command -v "$tool")"
        else
            echo "fail $tool: not on PATH" >&2
            fail=1
        fi
    done
    if command -v aspire >/dev/null 2>&1; then
        echo "ok   aspire: $(command -v aspire) (dev orchestration only)"
    else
        echo "info aspire: not on PATH; needed only for 'just dev'/'just start', not for 'just serve'"
    fi
    mise exec -- go version
    if [ ! -f .env ]; then
        printf '%s\n' \
            '# Local board credentials (git-ignored). Used by `just serve` and `just db-start`.' \
            '# Prefer your secret manager; these values are only a starting template.' \
            'POSTGRES_USER=coord' \
            'POSTGRES_PASSWORD=replace-with-a-local-password' \
            'POSTGRES_DB=coord' \
            'POSTGRES_HOST=localhost' \
            'POSTGRES_PORT=5432' > .env
        echo "wrote .env template (set POSTGRES_PASSWORD before db-start)"
    else
        echo "exists .env (leaving untouched)"
    fi
    if [ "$fail" -ne 0 ]; then exit 1; fi
    echo "next: just db-start && just serve && just install-cli && coord doctor"

# Build and run the API server production-style, no Aspire.
# Uses DATABASE_URL if set; otherwise derives it from POSTGRES_* environment variables.
serve port='17431': build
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

# Aggregate peer participation using the operator's PG* connection settings
engagement:
    psql -X -v ON_ERROR_STOP=1 -f experiments/coordination/engagement.sql
