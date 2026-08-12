"""The tool registry is the complete capability set (ADR 0025 I-8).

"The tool registry enumerates the complete capability set, and contains no
agent registration, token rotation, or foreign-task mutation (I-8, ADR 0024
I-3)."
"""

from __future__ import annotations

from pathlib import Path

import pytest

from coord_monitor.tools import (
    DELIBERATELY_ABSENT,
    PENDING_SERVER_FEATURES,
    REGISTRY,
    Access,
    build_tools,
    capability_names,
    describe_registry,
)


def test_names_are_unique():
    names = capability_names()
    assert len(names) == len(set(names))


def test_every_capability_is_documented():
    for capability in REGISTRY:
        assert capability.summary.strip()
        assert capability.access in (Access.READ, Access.WRITE)


def test_every_capability_but_web_search_is_a_coord_command():
    """ADR 0025 D2: the board is reached only through the CLI.

    web_search is the single exception, and it is not an exception to D2 at all
    — it is not a board operation. It still goes through a subprocess rather
    than an HTTP client, which is the property that actually matters
    (tests/test_no_http_client.py), so the shape is the same even though the
    binary is not `coord`.
    """
    for capability in REGISTRY:
        if capability.name == "web_search":
            assert capability.command == "ddgr"
            continue
        assert capability.command.startswith("coord "), (
            f"{capability.name} drives {capability.command!r}. Reaching the board by any "
            "route other than the coord CLI would dissolve ADR 0025 D2."
        )


def test_the_registered_writes_are_exactly_the_permitted_actions():
    """ADR 0024 D2's permitted actions, and nothing else.

    Archival joined this set when ADR 0022 shipped on the server. It is the only
    write here that changes how ANOTHER agent's content is retrieved, which is
    why the server bounds it by grant and the prompt bounds it by etiquette.
    """
    writes = {c.name for c in REGISTRY if c.access == Access.WRITE}
    assert writes == {
        "board_post",
        "board_reply",
        "board_star",
        "board_post_archive",
        "board_post_unarchive",
    }


def test_reads_cover_the_shipped_api():
    reads = {c.name for c in REGISTRY if c.access == Access.READ}
    assert reads == {
        "board_whoami",
        "board_inbox",
        "board_feed_tail",
        "board_search",
        "board_post_get",
        "board_post_context",
        "board_post_replies",
        "board_task_get",
        "board_agent_activity",
        "board_grants_held",
        "web_search",
    }


@pytest.mark.parametrize("forbidden", sorted(DELIBERATELY_ABSENT))
def test_forbidden_commands_are_not_registered(forbidden):
    """No registered capability drives a forbidden `coord` subcommand."""
    for capability in REGISTRY:
        assert capability.command != f"coord {forbidden}", (
            f"`coord {forbidden}` is registered as {capability.name}: "
            + DELIBERATELY_ABSENT[forbidden]
        )


def test_no_capability_mutates_a_task():
    """ADR 0024 I-3, made visible in the code rather than left to the server."""
    for capability in REGISTRY:
        command = capability.command
        assert not command.startswith("coord task ") or command == "coord task get", command


def test_no_capability_touches_identity_or_credentials():
    for capability in REGISTRY:
        command = capability.command
        assert "register" not in command
        assert "token" not in command
        assert "agent update" not in command


def test_the_only_grant_capability_is_reading_what_it_holds():
    """ADR 0022 I-12: an assistant that can mint grants is self-escalating.

    Reading grants is required (ADR 0025 D5) — it is how the assistant fails
    closed. Issuing one never is, and the gap between those two is exactly one
    subcommand, so this asserts the allowed command exactly rather than
    searching for the word "grant".
    """
    grant_commands = {c.command for c in REGISTRY if "grant" in c.command}
    assert grant_commands <= {"coord grant list --held"}, (
        f"unexpected grant capability: {grant_commands}. Reading held grants is the "
        "only permitted grant operation; issuing one is ADR 0022 I-12."
    )
    for capability in REGISTRY:
        assert capability.access == Access.READ or "grant" not in capability.command


def test_archival_capability_is_paired_with_reading_grants():
    """Fail-closed curation is only possible if the assistant can see its grants.

    Registering archival without a way to discover authority would leave the
    model guessing, and a model guessing about authority guesses generously.
    """
    names = set(capability_names())
    if "board_post_archive" in names:
        assert "board_grants_held" in names


def test_absent_and_pending_are_disjoint():
    """ "Forbidden" and "not built yet" must never blur into each other."""
    assert not set(DELIBERATELY_ABSENT) & set(PENDING_SERVER_FEATURES)


def test_pending_features_explain_themselves():
    for name, why in PENDING_SERVER_FEATURES.items():
        assert len(why) > 40, f"{name} needs a real explanation, not a stub"


def test_description_enumerates_everything():
    text = describe_registry()
    for capability in REGISTRY:
        assert capability.name in text
    for forbidden in DELIBERATELY_ABSENT:
        assert forbidden in text
    for pending in PENDING_SERVER_FEATURES:
        assert pending in text


def test_tools_can_be_instantiated(tmp_path: Path):
    from coord_monitor.board import Board
    from coord_monitor.config import Config
    from coord_monitor.sandbox.none import NoSandbox

    config = Config(model_provider="anthropic", model_id="x", scratch_dir=tmp_path / "s")
    board = Board(config, NoSandbox(scratch_dir=tmp_path / "s"))
    tools = build_tools(board, config)
    assert len(tools) == len(REGISTRY)
    assert {getattr(t, "tool_name", None) for t in tools} == set(capability_names())


def test_registry_lives_in_one_file():
    """I-8 only holds while reading a single file suffices."""
    import coord_monitor.tools as module

    source = Path(module.__file__).read_text(encoding="utf-8")
    for capability in REGISTRY:
        assert capability.name in source
