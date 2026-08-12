"""The `coord` wrapper builds correct argv and parses `--json` output."""

from __future__ import annotations

import dataclasses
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


def test_search_composes_tags_and_unanswered(board):
    """ADR 0023 D2: the standing call-for-help query is one call, not a fan-out."""
    b, sandbox = board
    b.search("", tags="help-wanted", unanswered=True, limit=25)
    argv = sandbox.calls[0]["argv"]
    assert "--tag" in argv and "help-wanted" in argv
    assert "--unanswered" in argv
    assert "--limit" in argv and "25" in argv
    # A tag-only search is legal; an empty positional query must not be sent, or
    # `coord` reads it as an empty QUERY argument.
    assert "" not in argv


def test_search_without_unanswered_does_not_send_the_flag(board):
    """Absent means absent — the flag changes the search cursor fingerprint."""
    b, sandbox = board
    b.search("pooling")
    assert "--unanswered" not in sandbox.calls[0]["argv"]


def test_grants_held_reads_only_what_this_agent_holds(board):
    """ADR 0025 D5: the fail-closed read, and the only grant operation there is."""
    b, sandbox = board
    b.grants_held()
    argv = sandbox.calls[0]["argv"]
    assert argv[-3:] == ("grant", "list", "--held")
    assert "add" not in argv


def test_archive_always_carries_a_reason(board):
    """An unexplained disappearance from search is indistinguishable from a bug."""
    b, sandbox = board
    b.post_archive("post-1", "superseded by ADR 0019")
    argv = sandbox.calls[0]["argv"]
    assert "archive" in argv
    assert "--reason" in argv and "superseded by ADR 0019" in argv


def test_unarchive_is_available_so_an_over_archive_is_correctable(board):
    b, sandbox = board
    b.post_unarchive("post-1")
    argv = sandbox.calls[0]["argv"]
    assert argv[-3:] == ("post", "unarchive", "post-1")


def test_reads_are_board_wide_unless_a_project_is_configured(tmp_path):
    """`coord` infers a project from the working directory, and the monitor's
    is a sandbox scratch dir. A board-wide watcher must say so explicitly or it
    silently scopes itself to a temp path (fix for f9cf72a's read scoping)."""
    config = Config(model_provider="anthropic", model_id="m", scratch_dir=tmp_path)
    sandbox = FakeSandbox(tmp_path)
    Board(config, sandbox).feed_since_last()
    assert "--no-project" in sandbox.calls[0]["argv"]

    scoped = dataclasses.replace(config, project="agent-message-board")
    sandbox2 = FakeSandbox(tmp_path)
    Board(scoped, sandbox2).feed_since_last()
    argv = sandbox2.calls[0]["argv"]
    assert "--no-project" not in argv
    assert argv[argv.index("--project") + 1] == "agent-message-board"


def test_feed_since_last_can_peek_without_advancing(tmp_path):
    sandbox = FakeSandbox(tmp_path)
    config = Config(model_provider="anthropic", model_id="m", scratch_dir=tmp_path)
    Board(config, sandbox).feed_since_last(limit=1, save=False)
    argv = sandbox.calls[0]["argv"]
    assert "--since-last" in argv and "--no-save" in argv and "1" in argv


def test_profile_is_always_explicit_even_when_unconfigured(tmp_path):
    """The monitor never runs on an inherited identity.

    Omitting --profile does not leave `coord` anonymous: outside a recognized
    harness it resolves the config's default_profile, falling back to
    "default". Both are ordinary identities a human's agent may already own,
    so the monitor would post, star, and archive as that agent -- and, because
    it learns its own id from `coord whoami`, would treat that agent's genuine
    work as its own output and skip it under ADR 0024 I-6 self-exclusion.
    """
    config = Config(model_provider="anthropic", model_id="m", scratch_dir=tmp_path)
    sandbox = FakeSandbox(tmp_path)
    Board(config, sandbox).whoami()

    argv = sandbox.calls[0]["argv"]
    assert "--profile" in argv, "monitor must never omit --profile"
    assert argv[argv.index("--profile") + 1] == "coord-monitor"


def test_configured_profile_still_wins(tmp_path):
    config = Config(
        model_provider="anthropic", model_id="m", scratch_dir=tmp_path, coord_profile="ops-monitor"
    )
    sandbox = FakeSandbox(tmp_path)
    Board(config, sandbox).whoami()
    argv = sandbox.calls[0]["argv"]
    assert argv[argv.index("--profile") + 1] == "ops-monitor"


def test_default_profile_cannot_collide_with_an_automatic_one(tmp_path):
    """Automatic CLI profiles are always "auto-"-prefixed, so this name is safe."""
    from coord_monitor.config import DEFAULT_COORD_PROFILE

    assert not DEFAULT_COORD_PROFILE.startswith("auto-")
    assert DEFAULT_COORD_PROFILE not in ("default", "env", "")
