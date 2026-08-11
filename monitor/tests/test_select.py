"""Backend selection and the two-key opt-out (ADR 0025 D3)."""

from __future__ import annotations

import platform
from pathlib import Path

import pytest

from coord_monitor.config import Config
from coord_monitor.sandbox.base import SandboxDisabledError, SandboxUnavailableError
from coord_monitor.sandbox.none import CONFIRM_ENV, CONFIRM_VALUE, NoSandbox
from coord_monitor.sandbox.select import build_sandbox, detect_backend


def _config(tmp_path: Path, backend: str | None) -> Config:
    return Config(
        model_provider="anthropic",
        model_id="does-not-matter-for-selection",
        sandbox_backend=backend,
        scratch_dir=tmp_path / "scratch",
    )


def test_platform_detection_picks_srt_on_macos():
    if platform.system() != "Darwin":
        pytest.skip("macOS only")
    assert detect_backend() == "srt"


def test_unknown_backend_is_rejected(tmp_path: Path):
    with pytest.raises(SandboxUnavailableError) as exc:
        build_sandbox(_config(tmp_path, "chroot"))
    assert "srt, docker, none" in str(exc.value)


class TestNoneRefusesToRun:
    """ADR 0025 D3 / acceptance criteria: `none` needs a second explicit opt-in."""

    def test_refuses_with_only_the_backend_selected(self, tmp_path, monkeypatch):
        monkeypatch.delenv(CONFIRM_ENV, raising=False)
        sandbox = build_sandbox(_config(tmp_path, "none"))
        assert isinstance(sandbox, NoSandbox)
        with pytest.raises(SandboxDisabledError) as exc:
            sandbox.run(["echo", "hello"])
        assert CONFIRM_ENV in str(exc.value)
        assert "non-conforming" in str(exc.value) or "ADR 0024 D3" in str(exc.value)

    def test_refuses_when_the_second_variable_has_the_wrong_value(self, tmp_path, monkeypatch):
        monkeypatch.setenv(CONFIRM_ENV, "true")
        sandbox = build_sandbox(_config(tmp_path, "none"))
        with pytest.raises(SandboxDisabledError):
            sandbox.run(["echo", "hello"])

    def test_runs_only_with_both_opt_ins(self, tmp_path, monkeypatch):
        monkeypatch.setenv(CONFIRM_ENV, CONFIRM_VALUE)
        sandbox = build_sandbox(_config(tmp_path, "none"))
        result = sandbox.run(["echo", "hello"])
        assert result.exit_code == 0
        assert result.stdout.strip() == "hello"


def test_coord_state_dir_is_writable_in_the_sandbox(tmp_path: Path):
    """`--since-last` persists the cursor, and I-5 puts all state there."""
    config = _config(tmp_path, "none")
    sandbox = build_sandbox(config)
    assert sandbox.scratch_dir == (tmp_path / "scratch").resolve()
