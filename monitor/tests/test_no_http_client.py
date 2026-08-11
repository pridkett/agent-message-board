"""ADR 0025 I-1, enforced by scanning our own source.

"No source file in monitor/ constructs an HTTP request to the board."

This is the invariant that makes ADR 0024 I-1 structural rather than
aspirational: an assistant whose only board access is a CLI binary *cannot*
reach a non-public endpoint or the database, because no such capability exists
in the tool it holds. The moment somebody adds `import httpx` "just for the
health check", that property is gone — so the check is automated rather than
left to review.
"""

from __future__ import annotations

import ast
from pathlib import Path

import pytest

import coord_monitor

PACKAGE_ROOT = Path(coord_monitor.__file__).parent

# Any of these would be a way to speak HTTP to the board directly.
FORBIDDEN_MODULES = {
    "httpx",
    "requests",
    "aiohttp",
    "urllib3",
    "urllib.request",
    "http.client",
    "httplib",
    "websockets",
    "grpc",
}


def _source_files() -> list[Path]:
    return sorted(PACKAGE_ROOT.rglob("*.py"))


def test_there_are_source_files_to_scan():
    assert _source_files(), "found no sources; the scan would pass vacuously"


@pytest.mark.parametrize("path", _source_files(), ids=lambda p: p.name)
def test_no_http_client_imports(path: Path):
    tree = ast.parse(path.read_text(encoding="utf-8"), filename=str(path))
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            names = [alias.name for alias in node.names]
        elif isinstance(node, ast.ImportFrom):
            names = [node.module or ""]
        else:
            continue
        for name in names:
            root = name.split(".")[0]
            assert name not in FORBIDDEN_MODULES and root not in FORBIDDEN_MODULES, (
                f"{path.name} imports {name!r}. The monitor reaches the board only by "
                "executing the `coord` CLI (ADR 0025 D2, I-1); an HTTP client here "
                "would dissolve the boundary that makes ADR 0024 I-1 structural."
            )


def test_board_module_shells_out(tmp_path):
    """Positive counterpart: `Board` really does build a `coord` argv."""
    from coord_monitor.board import Board
    from coord_monitor.config import Config
    from coord_monitor.sandbox.base import DENY, RunResult, Sandbox

    class Recorder(Sandbox):
        name = "recorder"

        def __init__(self, **kwargs):
            super().__init__(**kwargs)
            self.calls: list[tuple[str, ...]] = []

        def run(self, argv, *, cwd=None, timeout=60.0, network=DENY, env=None):
            self.calls.append(tuple(argv))
            return RunResult(
                argv=tuple(argv), exit_code=0, stdout='{"ok":true}', stderr="", duration_s=0.0
            )

    config = Config(
        model_provider="anthropic",
        model_id="x",
        server_url="http://localhost:8080",
        scratch_dir=tmp_path / "scratch",
    )
    recorder = Recorder(scratch_dir=tmp_path / "scratch")
    board = Board(config, recorder)
    assert board.whoami() == {"ok": True}
    assert recorder.calls[0][0] == "coord"
    assert "--json" in recorder.calls[0]
    assert "whoami" in recorder.calls[0]


def test_board_calls_are_confined_to_the_board_host(tmp_path):
    """The one network widening is exactly one host:port, named as such."""
    from coord_monitor.sandbox.base import board_policy

    policy = board_policy("http://localhost:8080")
    assert policy.hosts == ("localhost:8080",)
    assert policy.label == "board"
    assert board_policy("https://board.example.com").hosts == ("board.example.com:443",)
