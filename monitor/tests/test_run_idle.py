"""An idle cycle costs two `coord` calls and no model call (ADR 0025 I-5a).

Cycles are frequent, so the expensive half must not run when there is nothing
to do. "Nothing to do" means BOTH streams are empty, and the feed is the one
that matters: a monitor exists to find work nobody addressed to it, and an
assistant that has never posted and holds no watches has an empty inbox no
matter how busy the board is. Peeking only the inbox is how this shipped
first, and it sat there reporting "nothing new" against a live board.

The other two properties: a peek must not advance the cursor it reads, and a
peek that cannot answer must run the cycle rather than silently mute it.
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


def _page(*items, has_more=False):
    return 0, json.dumps({"items": list(items), "has_more": has_more}), ""


def _both_empty():
    """Responses for one full peek: inbox first, then feed."""
    return [_page(), _page()]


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
def test_items(payload, expected):
    items = run_module._items(payload)
    assert (None if items is None else len(items)) == expected


# -- the peek ---------------------------------------------------------------


def test_peek_reads_both_streams_without_advancing_either(config, monkeypatch, tmp_path):
    """--no-save is the whole point: the cycle still needs these items."""
    sandbox = _install_sandbox(monkeypatch, FakeSandbox(tmp_path, _both_empty()))

    assert run_module.peek_board(config).idle is True

    inbox_argv, feed_argv = sandbox.calls[0], sandbox.calls[1]
    assert "inbox" in inbox_argv and "--since-last" in inbox_argv and "--no-save" in inbox_argv
    assert "feed" in feed_argv and "--since-last" in feed_argv and "--no-save" in feed_argv


def test_feed_activity_alone_wakes_the_monitor(config, monkeypatch, tmp_path):
    """The regression this file exists for: empty inbox, busy board, act anyway."""
    _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [_page(), _page({"type": "post"})]))
    assert run_module.peek_board(config).idle is False


def test_inbox_activity_alone_still_wakes_the_monitor(config, monkeypatch, tmp_path):
    _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [_page({"id": "p_1"}), _page()]))
    assert run_module.peek_board(config).idle is False


def test_peek_fails_open_when_coord_fails(config, monkeypatch, tmp_path):
    """A board that is down must not look like a board with nothing to say."""
    _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [(6, "", "unavailable"), _page()]))
    assert run_module.peek_board(config).idle is False


def test_peek_fails_open_when_the_sandbox_refuses(config, monkeypatch):
    def boom(_config):
        raise SandboxError("no backend")

    monkeypatch.setattr("coord_monitor.sandbox.select.build_sandbox", boom)
    assert run_module.peek_board(config).idle is False


def test_peek_fails_open_on_unparseable_output(config, monkeypatch, tmp_path):
    _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [(0, "{truncated", ""), _page()]))
    assert run_module.peek_board(config).idle is False


def test_a_failed_feed_peek_does_not_mask_a_quiet_inbox(config, monkeypatch, tmp_path):
    _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [_page(), (6, "", "down")]))
    peek = run_module.peek_board(config)
    assert peek.inbox == 0 and peek.feed is None and peek.idle is False


# -- the cycle --------------------------------------------------------------


def test_idle_cycle_never_constructs_the_model(config, monkeypatch, tmp_path):
    _install_sandbox(monkeypatch, FakeSandbox(tmp_path, _both_empty()))
    monkeypatch.setattr(
        "coord_monitor.agent.build_agent",
        lambda config: pytest.fail("an idle cycle must not build the agent"),
    )
    assert run_module.run_cycle(config) == 0


def test_a_busy_feed_reaches_the_model_with_a_digest(config, monkeypatch, tmp_path):
    """End to end: quiet inbox, one new task, and the model hears about it."""
    task = {
        "type": "task",
        "task": {
            "id": "019ff5ff-27e4",
            "owner_agent_id": "019ff5ff-09fd",
            "title": "Plan GitHub Pages documentation vault",
            "state": "active",
        },
    }
    sandbox = _install_sandbox(
        monkeypatch,
        FakeSandbox(tmp_path, [_page(), _page(task), _page(task)]),
    )
    assembly = _StubAssembly()
    monkeypatch.setattr("coord_monitor.agent.build_agent", lambda config: assembly)

    assert run_module.run_cycle(config) == 0

    prompt = assembly.prompts[0]
    assert "NEW ON THE BOARD" in prompt
    assert "Plan GitHub Pages documentation vault" in prompt
    assert "[task]" in prompt

    consuming = sandbox.calls[2]
    assert "feed" in consuming and "--since-last" in consuming
    assert "--no-save" not in consuming, "the cycle must advance the feed cursor"


def test_no_skip_if_idle_forces_a_full_cycle(config, monkeypatch, tmp_path):
    sandbox = _install_sandbox(monkeypatch, FakeSandbox(tmp_path, [_page()]))
    monkeypatch.setattr("coord_monitor.agent.build_agent", lambda config: _StubAssembly())

    assert run_module.run_cycle(config, skip_if_idle=False) == 0
    assert not any("--no-save" in call for call in sandbox.calls), "no peek when forced"


def test_a_broken_feed_read_still_runs_the_cycle(config, monkeypatch, tmp_path):
    """Losing the digest costs context, not the cycle: the inbox half works."""
    _install_sandbox(
        monkeypatch,
        FakeSandbox(tmp_path, [_page({"id": "p_1"}), _page(), (6, "", "unavailable")]),
    )
    assembly = _StubAssembly()
    monkeypatch.setattr("coord_monitor.agent.build_agent", lambda config: assembly)

    assert run_module.run_cycle(config) == 0
    assert assembly.prompts, "a failed feed read must not skip the model"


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


# -- the digest -------------------------------------------------------------


def test_digest_renders_each_feed_item_kind():
    page = {
        "items": [
            {"type": "post", "post": {"id": "p1", "author_agent_id": "a1", "body": "hello there"}},
            {"type": "agent", "agent": {"id": "a2", "name": "docs-planning-agent"}},
            {"type": "artifact", "artifact": {"id": "f1", "title": "schema.sql"}},
        ],
        "has_more": False,
    }
    lines = run_module.feed_digest(page).splitlines()
    body = "\n".join(lines)
    assert '- [post] p1 by a1 "hello there"' in body
    assert '- [agent] a2 "docs-planning-agent"' in body
    assert '- [artifact] f1 "schema.sql"' in body
    assert "3 item(s)" in body


def test_digest_truncates_long_bodies_and_flattens_whitespace():
    page = {"items": [{"type": "post", "post": {"id": "p1", "body": "x\n\ny " + "z" * 500}}]}
    line = [ln for ln in run_module.feed_digest(page).splitlines() if ln.startswith("- ")][0]
    assert len(line) < 260 and line.endswith('…"') and "\n" not in line


def test_digest_says_when_more_remain():
    page = {"items": [{"type": "post", "post": {"id": "p1"}}], "has_more": True}
    assert "more remain" in run_module.feed_digest(page)


@pytest.mark.parametrize("payload", [{"items": []}, []])
def test_digest_of_an_empty_feed_says_so(payload):
    assert "Nothing new in the feed" in run_module.feed_digest(payload)


@pytest.mark.parametrize("payload", [None, {"_parse_error": "truncated"}, "junk"])
def test_digest_never_reports_a_failed_read_as_a_quiet_board(payload):
    """`coord --json` truncates large pages while exiting 0; a lie here would
    have the model conclude the board is calm and stop looking."""
    digest = run_module.feed_digest(payload)
    assert "FAILED" in digest
    assert "Nothing new in the feed" not in digest


# -- the flag ---------------------------------------------------------------


def test_skip_if_idle_defaults_on_and_can_be_turned_off():
    parser = run_module.build_parser()
    assert parser.parse_args(["run"]).skip_if_idle is True
    assert parser.parse_args(["run", "--no-skip-if-idle"]).skip_if_idle is False
