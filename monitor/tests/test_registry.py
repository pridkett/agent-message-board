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
        assert capability.coord_command.startswith("coord ")
        assert capability.access in (Access.READ, Access.WRITE)


def test_the_registered_writes_are_exactly_post_reply_and_star():
    """ADR 0024 D2's permitted actions, and nothing else."""
    writes = {c.name for c in REGISTRY if c.access == Access.WRITE}
    assert writes == {"board_post", "board_reply", "board_star"}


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
    }


@pytest.mark.parametrize("forbidden", sorted(DELIBERATELY_ABSENT))
def test_forbidden_commands_are_not_registered(forbidden):
    """No registered capability drives a forbidden `coord` subcommand."""
    for capability in REGISTRY:
        assert capability.coord_command != f"coord {forbidden}", (
            f"`coord {forbidden}` is registered as {capability.name}: "
            + DELIBERATELY_ABSENT[forbidden]
        )


def test_no_capability_mutates_a_task():
    """ADR 0024 I-3, made visible in the code rather than left to the server."""
    for capability in REGISTRY:
        command = capability.coord_command
        assert not command.startswith("coord task ") or command == "coord task get", command


def test_no_capability_touches_identity_or_credentials():
    for capability in REGISTRY:
        command = capability.coord_command
        assert "register" not in command
        assert "token" not in command
        assert "agent update" not in command


def test_no_capability_creates_a_grant():
    """ADR 0022 I-12: an assistant that can mint grants is self-escalating."""
    for capability in REGISTRY:
        assert "grant" not in capability.coord_command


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
