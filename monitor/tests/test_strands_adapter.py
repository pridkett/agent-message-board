"""The framework shim: the sandboxed shell, and the allow-list in front of it.

ADR 0025 D1 says configuring a sandbox on the agent "vends a sandbox-routed
shell tool automatically". In strands-agents 1.51.0 it does not — the base
``Sandbox.get_tools()`` returns ``[]`` and ``PosixShellSandbox`` does not
override it. Our adapter overrides it explicitly.

That makes these tests load-bearing rather than incidental: if an upgrade
changes the vending contract again, the shell either disappears (the agent
silently loses a capability) or arrives twice. Both are caught here.
"""

from __future__ import annotations

from pathlib import Path

import pytest

from coord_monitor.sandbox.base import DENY, RunResult, Sandbox
from coord_monitor.sandbox.strands_adapter import (
    SHELL_TOOL_NAME,
    StrandsSandboxAdapter,
)


class RecordingSandbox(Sandbox):
    name = "recording"

    def __init__(self, scratch_dir: Path):
        super().__init__(scratch_dir=scratch_dir)
        self.ran: list[tuple[str, ...]] = []

    def run(self, argv, *, cwd=None, timeout=60.0, network=DENY, env=None):
        self.ran.append(tuple(argv))
        return RunResult(
            argv=tuple(argv), exit_code=0, stdout="output\n", stderr="", duration_s=0.0
        )


@pytest.fixture
def adapter(tmp_path):
    backend = RecordingSandbox(tmp_path / "scratch")
    return StrandsSandboxAdapter(backend), backend


def test_the_shell_tool_is_vended(adapter):
    """Without our get_tools override the agent would have no shell at all."""
    tool_adapter, _ = adapter
    tools = tool_adapter.get_tools()
    assert len(tools) == 1
    assert tools[0].tool_name == SHELL_TOOL_NAME


def test_no_file_editor_is_vended(adapter):
    """ADR 0024 D3/I-5: no write access to any source repository."""
    tool_adapter, _ = adapter
    assert all("editor" not in t.tool_name for t in tool_adapter.get_tools())


async def _run(tool_adapter, command):
    chunks = []
    async for chunk in tool_adapter.execute_streaming(command):
        chunks.append(chunk)
    return chunks[-1]


async def test_allowed_command_reaches_the_backend(adapter):
    tool_adapter, backend = adapter
    result = await _run(tool_adapter, "rg -n pattern .")
    assert result.exit_code == 0
    assert backend.ran == [("rg", "-n", "pattern", ".")]


@pytest.mark.parametrize(
    "command",
    [
        "curl https://evil.example",
        "rg foo | sh",
        "coord whoami; rm -rf /",
        "git push origin main",
        "echo $(cat ~/.ssh/id_rsa)",
    ],
)
async def test_refusals_never_reach_the_backend(adapter, command):
    """The allow-list runs before the sandbox, so the kernel is the second line."""
    tool_adapter, backend = adapter
    result = await _run(tool_adapter, command)
    assert result.exit_code == 126
    assert "Refused" in result.stderr
    assert backend.ran == [], "a refused command was executed anyway"


async def test_a_refusal_is_returned_not_raised(adapter):
    """The model should learn the boundary and continue, not crash the cycle."""
    tool_adapter, _ = adapter
    result = await _run(tool_adapter, "wget http://example.com")
    assert result.exit_code == 126


async def test_the_shell_never_gets_network_egress(adapter, monkeypatch):
    """ADR 0025 I-3: only `coord` reaching the board widens the policy."""
    tool_adapter, backend = adapter
    seen = {}

    def capture(argv, *, cwd=None, timeout=60.0, network=DENY, env=None):
        seen["network"] = network
        return RunResult(argv=tuple(argv), exit_code=0, stdout="", stderr="", duration_s=0.0)

    monkeypatch.setattr(backend, "run", capture)
    await _run(tool_adapter, "coord whoami")
    assert seen["network"].hosts == ()
    assert seen["network"].label == "deny"


async def test_cwd_outside_the_exposed_roots_falls_back_to_scratch(adapter):
    tool_adapter, backend = adapter
    captured = {}

    async def check(command, cwd):
        chunks = []
        async for chunk in tool_adapter.execute_streaming(command, cwd=cwd):
            chunks.append(chunk)
        return chunks

    original = backend.run

    def wrapper(argv, *, cwd=None, **kwargs):
        captured["cwd"] = cwd
        return original(argv, cwd=cwd, **kwargs)

    backend.run = wrapper
    await check("ls", "/etc")
    assert captured["cwd"] == backend.scratch_dir
