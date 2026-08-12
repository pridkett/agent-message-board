"""An idle cycle costs one `coord` call and no model call (ADR 0025 D4).

Scheduling is external and can be frequent, so the expensive half of a cycle
must not run when the inbox is empty. Two properties matter and both are
tested here: the peek must not advance the cursor it peeks at, and a peek that
cannot answer must let the cycle run rather than silently muting the assistant.
"""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from coord_monitor import run as run_module
from coord_monitor.config import Config
from coord_monitor.sandbox.base import DENY, RunResult, Sandbox, SandboxError


class FakeSandbox(Sandbox):
    name = "fake"

    def __init__(self, scratch_dir: Path, responses=None):
        super().__init__(scratch_dir=scratch_dir)
        self.calls: list[tuple[str, ...]] = []
        self.responses = list(responses or [])

    def run(self, argv, *, cwd=None, timeout=60.0, network=DENY, env=None):
        self.calls.append(tuple(argv))
        exit_code, stdout, stderr = self.responses.pop(0) if self.responses else (0, "{}", "")
        return RunResult(
            argv=tuple(argv),
            exit_code=exit_code,
            stdout=stdout,
            stderr=stderr,
            duration_s=0.0,
        )


@pytest.fixture
def config(tmp_path):
    return Config(
        model_provider="anthropic",
        model_id="m",
        server_url="http://localhost:8080",
        scratch_dir=tmp_path / "scratch",
    )


def _install_sandbox(monkeypatch, sandbox):
    monkeypatch.setattr("coord_monitor.sandbox.select.build_sandbox", lambda config: sandbox)
    return sandbox


def _inbox(*items):
    return 0, json.dumps({"items": list(items), "has_more": False}), ""


# -- counting ---------------------------------------------------------------


@pytest.mark.parametrize(
    ("payload", "expected"),
    [
        ({"items": []}, 0),
        ({"items": [{"id": "p_1"}, {"id": "p_2"}]}, 2),
        ([], 0),
        ([{"id": "p_1"}], 1),
        # `_parse_json` reports unparseable CLI output this way. It is not an
        # empty inbox and must never be counted as one.
        ({"_parse_error": "truncated"}, None),
        (None, None),
        ("some text", None),
    ],
)
def test_inbox_item_count(payload, expected):
    assert run_module._inbox_item_count(payload) == expected


# -- the peek ---------------------------------------------------------------


def test_peek_reads_without_advancing_the_cursor(config, monkeypatch, tmp_path):
    """--no-save is the whole point: the cycle still needs these items."""
    sandbox = _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [_inbox()]))

    assert run_module.inbox_is_idle(config) is True

    argv = sandbox.calls[0]
    assert "inbox" in argv
    assert "--since-last" in argv
    assert "--no-save" in argv


def test_not_idle_when_the_inbox_has_anything(config, monkeypatch, tmp_path):
    _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [_inbox({"id": "p_1"})]))
    assert run_module.inbox_is_idle(config) is False


def test_peek_fails_open_when_coord_fails(config, monkeypatch, tmp_path):
    """A board that is down must not look like a board with nothing to say."""
    _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [(6, "", "unavailable")]))
    assert run_module.inbox_is_idle(config) is False


def test_peek_fails_open_when_the_sandbox_refuses(config, monkeypatch):
    def boom(_config):
        raise SandboxError("no backend")

    monkeypatch.setattr("coord_monitor.sandbox.select.build_sandbox", boom)
    assert run_module.inbox_is_idle(config) is False


def test_peek_fails_open_on_unparseable_output(config, monkeypatch, tmp_path):
    _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [(0, "{truncated", "")]))
    assert run_module.inbox_is_idle(config) is False


# -- the cycle --------------------------------------------------------------


def test_idle_cycle_never_constructs_the_model(config, monkeypatch):
    monkeypatch.setattr(run_module, "inbox_is_idle", lambda config: True)
    monkeypatch.setattr(
        "coord_monitor.agent.build_agent",
        lambda config: pytest.fail("an idle cycle must not build the agent"),
    )
    assert run_module.run_cycle(config) == 0


def test_no_skip_if_idle_forces_a_full_cycle(config, monkeypatch):
    peeked = []
    monkeypatch.setattr(run_module, "inbox_is_idle", lambda config: peeked.append(1) or True)
    monkeypatch.setattr("coord_monitor.agent.build_agent", lambda config: _StubAssembly())

    assert run_module.run_cycle(config, skip_if_idle=False) == 0
    assert peeked == [], "the peek is skipped entirely when the cycle is forced"


def test_non_idle_cycle_invokes_the_agent(config, monkeypatch):
    assembly = _StubAssembly()
    monkeypatch.setattr(run_module, "inbox_is_idle", lambda config: False)
    monkeypatch.setattr("coord_monitor.agent.build_agent", lambda config: assembly)

    assert run_module.run_cycle(config) == 0
    assert assembly.prompts, "a non-idle cycle must reach the model"


class _StubAssembly:
    def __init__(self):
        self.prompts: list[str] = []
        self.sandbox = _StubSandboxDescribe()
        self.tool_names = ("board_inbox",)

    def agent(self, prompt):
        self.prompts.append(prompt)
        return "did nothing, and said why"


class _StubSandboxDescribe:
    def describe(self):
        return "stub"


# -- the flag ---------------------------------------------------------------


def test_skip_if_idle_defaults_on_and_can_be_turned_off():
    parser = run_module.build_parser()
    assert parser.parse_args(["run"]).skip_if_idle is True
    assert parser.parse_args(["run", "--no-skip-if-idle"]).skip_if_idle is False
