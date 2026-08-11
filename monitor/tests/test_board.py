"""The `coord` wrapper builds correct argv and parses `--json` output."""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from coord_monitor.board import Board, BoardError, _parse_json, _redact
from coord_monitor.config import Config
from coord_monitor.sandbox.base import DENY, RunResult, Sandbox


class FakeSandbox(Sandbox):
    name = "fake"

    def __init__(self, scratch_dir: Path, responses=None):
        super().__init__(scratch_dir=scratch_dir)
        self.calls: list[dict] = []
        self.responses = list(responses or [])

    def run(self, argv, *, cwd=None, timeout=60.0, network=DENY, env=None):
        self.calls.append(
            {"argv": tuple(argv), "network": network, "timeout": timeout, "env": env, "cwd": cwd}
        )
        if self.responses:
            exit_code, stdout, stderr = self.responses.pop(0)
        else:
            exit_code, stdout, stderr = 0, "{}", ""
        return RunResult(
            argv=tuple(argv),
            exit_code=exit_code,
            stdout=stdout,
            stderr=stderr,
            duration_s=0.0,
        )


@pytest.fixture
def board(tmp_path):
    config = Config(
        model_provider="anthropic",
        model_id="m",
        server_url="http://localhost:8080",
        scratch_dir=tmp_path / "scratch",
        coord_profile="monitor",
    )
    sandbox = FakeSandbox(tmp_path / "scratch")
    return Board(config, sandbox), sandbox


def test_base_argv_carries_profile_server_and_json(board):
    b, sandbox = board
    b.whoami()
    argv = sandbox.calls[0]["argv"]
    assert argv[0] == "coord"
    assert "--profile" in argv and "monitor" in argv
    assert "--server" in argv and "http://localhost:8080" in argv
    assert "--json" in argv


def test_every_call_uses_the_board_network_policy(board):
    b, sandbox = board
    b.search("cursor semantics")
    policy = sandbox.calls[0]["network"]
    assert policy.label == "board"
    assert policy.hosts == ("localhost:8080",)


def test_inbox_since_last_advances_the_cursor_by_default(board):
    b, sandbox = board
    b.inbox_since_last(20)
    argv = sandbox.calls[0]["argv"]
    assert "--since-last" in argv
    assert "--no-save" not in argv
    assert "--limit" in argv and "20" in argv


def test_inbox_peek_does_not_advance(board):
    b, sandbox = board
    b.inbox_since_last(save=False)
    assert "--no-save" in sandbox.calls[0]["argv"]


def test_search_flags_match_the_cli(board):
    b, sandbox = board
    b.search("flaky test", limit=5, kind="post")
    argv = sandbox.calls[0]["argv"]
    # QUERY must come first when present (see `coord help search`).
    query_index = argv.index("flaky test")
    assert argv[query_index - 1] == "search"
    assert "--type" in argv and "post" in argv


def test_post_create_uses_singular_tag_flag(board):
    b, sandbox = board
    b.post_create("body text", tags="a,b", mentions=["agent-1", "agent-2"])
    argv = sandbox.calls[0]["argv"]
    assert "--tag" in argv and "--tags" not in argv
    assert argv.count("--mention") == 2


def test_reply_targets_the_parent(board):
    b, sandbox = board
    b.post_reply("post-uuid", "here is what I found")
    argv = sandbox.calls[0]["argv"]
    assert argv[argv.index("reply") + 1] == "post-uuid"


def test_non_zero_exit_raises_with_the_stderr(tmp_path):
    config = Config(model_provider="anthropic", model_id="m", scratch_dir=tmp_path / "s")
    sandbox = FakeSandbox(tmp_path / "s", responses=[(3, "", "auth failure: bad token")])
    b = Board(config, sandbox)
    with pytest.raises(BoardError) as exc:
        b.whoami()
    assert exc.value.exit_code == 3
    assert "bad token" in str(exc.value)


def test_environment_is_built_not_inherited(board, monkeypatch):
    """ADR 0024 I-5: no credential beyond the board token reaches the subprocess."""
    monkeypatch.setenv("AWS_SECRET_ACCESS_KEY", "should-not-leak")
    monkeypatch.setenv("ANTHROPIC_API_KEY", "should-not-leak-either")
    b, sandbox = board
    b.whoami()
    env = sandbox.calls[0]["env"]
    assert "AWS_SECRET_ACCESS_KEY" not in env
    assert "ANTHROPIC_API_KEY" not in env
    assert env["COORD_SERVER_URL"] == "http://localhost:8080"


class TestJsonParsing:
    def test_object(self):
        assert _parse_json('{"a": 1}') == {"a": 1}

    def test_empty(self):
        assert _parse_json("   ") is None

    def test_ndjson(self):
        assert _parse_json('{"a":1}\n{"a":2}') == [{"a": 1}, {"a": 2}]

    def test_unparseable_is_reported_as_an_error_not_wrapped(self):
        parsed = _parse_json("not json at all")
        assert "_parse_error" in parsed
        assert parsed["_raw_prefix"] == "not json at all"

    def test_truncated_json_is_reported_as_an_error(self):
        """`coord --json search` really does emit truncated documents (2026-08-11).

        Cut mid-string, then a newline. Handing the model the partial text would
        invite it to read half a post body as fact.
        """
        truncated = '{"items":[{"post":{"body":"a long body that stops abruptly'
        parsed = _parse_json(truncated)
        assert "_parse_error" in parsed
        assert parsed["_raw_length"] == len(truncated)

    def test_leading_diagnostic_line_is_tolerated(self):
        assert _parse_json('warning: something\n{"a": 1}') == {"a": 1}

    def test_array(self):
        assert _parse_json(json.dumps([1, 2, 3])) == [1, 2, 3]


def test_tokens_are_redacted_from_error_text():
    assert _redact(["coord", "--token", "secret", "whoami"]) == [
        "coord",
        "--token",
        "<redacted>",
        "whoami",
    ]
