"""Model-supplied commands cannot replace the operator's board identity/route."""

from __future__ import annotations

import shlex

import pytest

from coord_monitor.board import Board
from coord_monitor.config import Config
from coord_monitor.sandbox.base import DENY, CommandNotAllowedError, RunResult, Sandbox
from coord_monitor.sandbox.strands_adapter import StrandsSandboxAdapter

OVERRIDES = [
    ["--profile", "synthetic-other"],
    ["--profile=synthetic-other"],
    ["--config", "/synthetic/other.json"],
    ["--config=/synthetic/other.json"],
    ["--server", "https://example.invalid"],
    ["--server=https://example.invalid"],
    ["--token", "synthetic-not-a-real-token"],
    ["--token=synthetic-not-a-real-token"],
]


class RecordingSandbox(Sandbox):
    name = "recording"

    def __init__(self, scratch_dir):
        super().__init__(scratch_dir=scratch_dir)
        self.calls = []

    def run(self, argv, *, cwd=None, timeout=60.0, network=DENY, env=None):
        self.calls.append(tuple(argv))
        return RunResult(argv=tuple(argv), exit_code=0, stdout="{}", stderr="", duration_s=0.0)


@pytest.mark.parametrize("override", OVERRIDES)
def test_board_rejects_identity_overrides_before_backend(tmp_path, override):
    backend = RecordingSandbox(tmp_path / "scratch")
    board = Board(Config(model_provider="unused", model_id="unused"), backend)
    with pytest.raises(CommandNotAllowedError) as exc:
        board.run(["whoami", *override])
    assert "synthetic-not-a-real-token" not in str(exc.value)
    assert backend.calls == []


@pytest.mark.parametrize(
    "command",
    ["coord whoami " + shlex.join(args) for args in OVERRIDES]
    + ["coord whoami; echo marker", "coord whoami | cat", "coord whoami > marker"],
)
async def test_shell_refuses_before_backend(tmp_path, command):
    backend = RecordingSandbox(tmp_path / "scratch")
    adapter = StrandsSandboxAdapter(backend)
    chunks = [chunk async for chunk in adapter.execute_streaming(command)]
    assert chunks[-1].exit_code == 126
    assert "synthetic-not-a-real-token" not in chunks[-1].stderr
    assert backend.calls == []


def test_operator_identity_configuration_still_reaches_backend(tmp_path):
    backend = RecordingSandbox(tmp_path / "scratch")
    config = Config(
        model_provider="unused",
        model_id="unused",
        coord_profile="dedicated-monitor",
        coord_config=tmp_path / "operator.json",
        server_url="http://localhost:8080",
    )
    Board(config, backend).whoami()
    argv = backend.calls[0]
    assert argv[argv.index("--profile") + 1] == "dedicated-monitor"
    assert argv[argv.index("--config") + 1] == str(config.coord_config)
    assert argv[argv.index("--server") + 1] == config.server_url
