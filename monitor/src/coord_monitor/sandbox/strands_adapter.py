"""The D6 shim between our ``Sandbox`` and the framework's (ADR 0025 D6).

Strands makes ``Sandbox`` a framework primitive: pass one to ``Agent(...,
sandbox=...)`` and it vends a sandbox-routed shell tool automatically. That is
the property ADR 0025 D1 chose the framework for. But the framework's sandbox
surface is also its newest, so the coupling is confined to this one file:

- our backends (``srt``, ``docker``, ``none``) know nothing about Strands;
- the tool registry and the agent know nothing about the framework's sandbox
  types;
- a breaking rename upstream, or the fallback to the OpenAI Agents SDK named in
  ADR 0025 D1, is a rewrite of this file rather than of the assistant.

The adapter also inserts the argv allow-list between the model and the kernel.
Strands' shell tool hands over a *command string*; we refuse anything needing a
shell to mean what it says and refuse any binary outside ``ALLOWED_COMMANDS``,
before the backend is asked to confine it.

DISCREPANCY WITH ADR 0025 D1, recorded rather than papered over: the ADR says
"Configuring a sandbox on the agent vends a sandbox-routed shell tool
automatically." In strands-agents 1.51.0 it does not. ``Sandbox.get_tools()``
returns ``[]`` on the base class and ``PosixShellSandbox`` does not override it,
so passing ``sandbox=`` to an ``Agent`` routes the *built-in* tools through the
sandbox but registers no shell. The framework supplies ``make_shell`` for this
and expects each sandbox to vend its own, which is what ``get_tools`` below
does. The ADR's substantive claim still holds — confinement is the framework's
supported path rather than bespoke code — but the wiring is one explicit method,
not automatic.

We vend the shell only, deliberately not ``make_file_editor``: the monitor holds
no write access to any source repository (ADR 0024 D3, I-5), so a file-editing
tool would be a capability nobody asked for.
"""

from __future__ import annotations

from collections.abc import AsyncGenerator
from pathlib import Path
from typing import Any

from ..allowlist import check_command_string
from .base import DENY, CommandNotAllowedError, SandboxError
from .base import Sandbox as CoordSandbox

try:  # pragma: no cover - exercised only when the framework is installed
    from strands.sandbox import ExecutionResult, PosixShellSandbox, StreamChunk
    from strands.vended_tools import make_shell

    _STRANDS_AVAILABLE = True
except ImportError:  # pragma: no cover
    _STRANDS_AVAILABLE = False
    PosixShellSandbox = object  # type: ignore[assignment,misc]
    ExecutionResult = None  # type: ignore[assignment]
    StreamChunk = None  # type: ignore[assignment]
    make_shell = None  # type: ignore[assignment]

SHELL_TOOL_NAME = "sandbox_shell"

SHELL_TOOL_DESCRIPTION = """\
Run one read-only command inside the sandbox and return its output.

This is NOT a shell. Exactly one allow-listed program runs, as an argument
vector: pipelines, redirection, command substitution, chaining, and multiple
lines are all refused. There is no network access.

Allowed programs: coord, git (read-only subcommands only), rg, cat, head, tail,
ls, find, wc, file, sort, uniq, jq, sed, awk, date, echo.

Prefer the board_* capabilities for anything on the board; use this for reading
local repositories. If a command is refused, that is the boundary working —
adapt rather than looking for another route.\
"""


class StrandsSandboxAdapter(PosixShellSandbox):  # type: ignore[misc,valid-type]
    """Expose a ``coord_monitor`` sandbox as a Strands sandbox.

    ``PosixShellSandbox`` needs only ``execute_streaming``; file reads, writes,
    listing, and code execution are all derived from it, which means they too
    are routed through our backend and our allow-list rather than through
    anything ambient.
    """

    def __init__(self, backend: CoordSandbox, *, timeout: float = 60.0) -> None:
        if not _STRANDS_AVAILABLE:  # pragma: no cover
            raise RuntimeError("strands-agents is not installed; run `uv sync` in monitor/ first.")
        super().__init__()
        self.backend = backend
        self.default_timeout = timeout

    def get_tools(self) -> list[Any]:
        """Vend the sandbox-routed shell, and nothing else.

        The framework calls this when the agent initializes. See the module
        docstring: the base class vends nothing, so without this override an
        agent configured with a sandbox has no shell at all.
        """
        return [make_shell(sandbox=self, name=SHELL_TOOL_NAME, description=SHELL_TOOL_DESCRIPTION)]

    async def execute_streaming(
        self,
        command: str,
        *,
        timeout: float | None = None,
        cwd: str | None = None,
        env: dict[str, str] | None = None,
        **kwargs: Any,
    ) -> AsyncGenerator[Any, None]:
        """Check, then confine, then run. Refusals are returned as output.

        A refusal is deliberately *not* raised: the model asked for something
        outside the boundary, and the useful outcome is that it learns the
        boundary exists and continues. An exception would end the cycle and
        teach it nothing.
        """
        try:
            argv = check_command_string(command)
        except CommandNotAllowedError as exc:
            yield StreamChunk(data=f"{exc}\n", stream_type="stderr")
            yield ExecutionResult(exit_code=126, stdout="", stderr=str(exc))
            return

        # The model may name a working directory, but only one the sandbox
        # already exposes: the scratch dir or a configured read root. Anything
        # else falls back to scratch rather than becoming a way to probe paths.
        working_dir = self.backend.scratch_dir
        if cwd:
            candidate = Path(cwd).resolve()
            permitted = (self.backend.scratch_dir, *self.backend.read_roots)
            if any(candidate == root or root in candidate.parents for root in permitted):
                working_dir = candidate

        try:
            result = self.backend.run(
                argv,
                cwd=working_dir,
                timeout=timeout if timeout is not None else self.default_timeout,
                network=DENY,  # the shell tool never gets egress (ADR 0025 I-3)
                env=env,
            )
        except SandboxError as exc:
            message = f"Sandbox refused this command: {exc}\n"
            yield StreamChunk(data=message, stream_type="stderr")
            yield ExecutionResult(exit_code=126, stdout="", stderr=message)
            return

        if result.stdout:
            yield StreamChunk(data=result.stdout, stream_type="stdout")
        if result.stderr:
            yield StreamChunk(data=result.stderr, stream_type="stderr")
        yield ExecutionResult(
            exit_code=result.exit_code,
            stdout=result.stdout,
            stderr=result.stderr,
        )
