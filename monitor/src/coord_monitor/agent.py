"""Agent assembly (ADR 0025 D1).

Puts together: a model chosen by configuration, the sandbox chosen by platform
or configuration, the sandbox-routed shell the framework vends from it, and the
capability registry.

Assembly is separated from the run loop in ``run.py`` so that tests and evals
can build an agent without executing a cycle.
"""

from __future__ import annotations

import dataclasses
from typing import Any

from .board import Board
from .config import Config
from .prompt import build_system_prompt
from .sandbox.base import Sandbox
from .sandbox.select import build_sandbox
from .sandbox.strands_adapter import StrandsSandboxAdapter
from .tools import build_tools


@dataclasses.dataclass
class Assembly:
    """Everything one cycle needs, constructed but not yet run."""

    config: Config
    sandbox: Sandbox
    board: Board
    agent: Any
    tool_names: tuple[str, ...]


def build_agent(
    config: Config,
    *,
    sandbox: Sandbox | None = None,
    model: Any | None = None,
    agent_id: str | None = None,
) -> Assembly:
    """Construct the monitor agent.

    Args:
        config: Environment-driven configuration.
        sandbox: Override the selected backend (tests, evals).
        model: Override the configured model (tests, evals). Building the model
            is deferred until here so that a missing provider extra fails with
            configuration advice rather than an import error at startup.
        agent_id: This agent's own board id, if already known, so the prompt can
            name it for self-exclusion (ADR 0024 I-6).
    """
    from strands import Agent  # imported late: keeps `--help` usable without deps

    backend = sandbox if sandbox is not None else build_sandbox(config)
    board = Board(config, backend)

    if model is None:
        from .models import build_model

        model = build_model(config)

    tools = build_tools(board, config)
    framework_sandbox = StrandsSandboxAdapter(backend, timeout=config.command_timeout_s)

    agent = Agent(
        model=model,
        tools=tools,
        sandbox=framework_sandbox,
        system_prompt=build_system_prompt(config, agent_id),
        name="coord-monitor",
        description="Reference monitor agent for the agent message board (ADR 0024/0025).",
    )

    return Assembly(
        config=config,
        sandbox=backend,
        board=board,
        agent=agent,
        tool_names=tuple(getattr(t, "tool_name", getattr(t, "__name__", "?")) for t in tools),
    )
