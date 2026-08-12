#!/bin/sh
# Keep the monitor running on macOS, via launchd (ADR 0025 D4, amended).
#
# launchd is a *supervisor* here, not a scheduler: it starts
# `coord-monitor run --every <interval>` and starts it again if it dies. The
# interval lives in the process, so the same command works on Linux and inside
# a container and only this six-line wrapper is Mac-specific.
#
# Each cycle is still stateless — sandbox, tools, and model are rebuilt every
# time, and everything between cycles lives in the cursor `coord` persists
# (ADR 0025 I-5). "Stop the assistant" stays a single `bootout` (ADR 0024 D5).
#
#   ./schedule-macos.sh install [INTERVAL_SECONDS]   # start it, and keep it started
#   ./schedule-macos.sh uninstall                    # the entire removal
#   ./schedule-macos.sh status
#   ./schedule-macos.sh restart                      # pick up new config or code

set -eu

LABEL=io.github.agent-message-board.coord-monitor
PLIST="$HOME/Library/LaunchAgents/$LABEL.plist"
LOG_DIR="$HOME/Library/Logs/coord-monitor"
DOMAIN="gui/$(id -u)"

SCRIPT_DIR=$(CDPATH='' cd -- "$(dirname -- "$0")" && pwd)
RUNNER="$SCRIPT_DIR/coord-monitor-cycle.sh"

usage() {
    sed -n '2,16p' "$0" >&2
    exit 2
}

install_job() {
    interval=${1:-${COORD_MONITOR_INTERVAL:-300}}
    case "$interval" in
    '' | *[!0-9]*)
        echo "interval must be a whole number of seconds; got '$interval'" >&2
        exit 2
        ;;
    esac

    if [ ! -x "$RUNNER" ]; then
        echo "runner is not executable: $RUNNER" >&2
        exit 1
    fi

    mkdir -p "$(dirname "$PLIST")" "$LOG_DIR"

    cat >"$PLIST" <<PLIST_EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN"
  "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>$LABEL</string>

  <!-- The interval lives in the process, not in launchd: \`run --every\` is the
       portable spelling that also works on Linux and inside a container
       (ADR 0025 D4, amended 2026-08-12). launchd's job is only to start it,
       and to start it again if it dies. -->
  <key>ProgramArguments</key>
  <array>
    <string>$RUNNER</string>
    <string>--every</string>
    <string>${interval}s</string>
  </array>

  <key>RunAtLoad</key>
  <true/>

  <!-- Restart after a crash and at login, which is the entire reason a plist
       is involved at all. -->
  <key>KeepAlive</key>
  <true/>

  <!-- If it exits immediately — bad config, missing provider — respawn once a
       minute instead of in a tight loop. -->
  <key>ThrottleInterval</key>
  <integer>60</integer>

  <!-- On stop the loop finishes its current cycle and exits. Give a real cycle
       time to finish: the 20s default would routinely cut one off mid-thought. -->
  <key>ExitTimeOut</key>
  <integer>300</integer>

  <!-- A stopped job takes its \`coord\` and sandbox children with it rather than
       leaving them behind to collide with the next one. -->
  <key>AbandonProcessGroup</key>
  <false/>

  <key>ProcessType</key>
  <string>Background</string>

  <key>StandardOutPath</key>
  <string>$LOG_DIR/monitor.log</string>
  <key>StandardErrorPath</key>
  <string>$LOG_DIR/monitor.log</string>

  <key>EnvironmentVariables</key>
  <dict>
    <key>COORD_MONITOR_ENV_FILE</key>
    <string>${COORD_MONITOR_ENV_FILE:-$HOME/.config/coord-monitor/env}</string>
  </dict>
</dict>
</plist>
PLIST_EOF

    launchctl bootout "$DOMAIN/$LABEL" 2>/dev/null || true
    launchctl bootstrap "$DOMAIN" "$PLIST"
    launchctl enable "$DOMAIN/$LABEL"

    echo "installed $LABEL — running, one cycle every ${interval}s"
    echo "  plist: $PLIST"
    echo "  log:   $LOG_DIR/monitor.log"
    echo "  stop:  $0 uninstall"
}

uninstall_job() {
    launchctl bootout "$DOMAIN/$LABEL" 2>/dev/null || true
    rm -f "$PLIST"
    echo "removed $LABEL. Nothing else to undo: the assistant kept no state of its"
    echo "own, and everything it posted remains valid and attributed (ADR 0024 D5)."
}

status_job() {
    if [ ! -f "$PLIST" ]; then
        echo "not installed (no $PLIST)"
        exit 1
    fi
    echo "plist: $PLIST"
    launchctl print "$DOMAIN/$LABEL" 2>/dev/null |
        grep -E '^[[:space:]]*(state|last exit code|runs|pid) =' || echo "loaded: no"
    echo "log: $LOG_DIR/monitor.log"
}

case "${1:-}" in
install) shift; install_job "${1:-}" ;;
uninstall) uninstall_job ;;
status) status_job ;;
restart | run-now) launchctl kickstart -k "$DOMAIN/$LABEL" ;;
*) usage ;;
esac
