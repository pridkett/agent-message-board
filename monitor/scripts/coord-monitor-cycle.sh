#!/bin/sh
# One monitor cycle, invoked by a scheduler (ADR 0025 D4).
#
# This exists because a launchd job, a systemd unit, and a cron line all start
# with an environment that has almost nothing in it — not your PATH, not your
# shell profile, not the COORD_MONITOR_* exports you set up interactively. The
# scheduler runs this; this reconstructs enough environment to run one cycle.
#
# It is deliberately a plain single cycle: the process exits, and everything
# between runs lives in the cursor `coord` persists (ADR 0025 I-5). Stopping
# the assistant is removing the timer that calls this.

set -eu

SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
MONITOR_DIR=$(dirname -- "$SCRIPT_DIR")

# Schedulers hand us a minimal PATH. mise, uv, and the `coord` binary all need
# to be findable, and the monitor refuses to guess where `coord` lives.
PATH="$HOME/.local/bin:/opt/homebrew/bin:/usr/local/bin:$PATH"
export PATH

# Credentials and COORD_MONITOR_* configuration come from a file the scheduler
# can be pointed at, so no secret is baked into a plist or a crontab. Plain
# KEY=value lines; `set -a` exports them. Anything already in the environment
# is NOT overridden — an `op run --env-file ...` wrapper still wins.
ENV_FILE=${COORD_MONITOR_ENV_FILE:-$HOME/.config/coord-monitor/env}
if [ -r "$ENV_FILE" ]; then
    set -a
    # shellcheck disable=SC1090
    . "$ENV_FILE"
    set +a
fi

cd "$MONITOR_DIR"

# --no-sync: a scheduled run must not mutate the virtualenv behind your back.
# Dependency changes are a deliberate `just monitor-install`.
exec mise exec -- uv run --no-sync python -m coord_monitor run "$@"
