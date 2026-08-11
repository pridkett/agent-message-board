"""The unsandboxed backend, which refuses to run (ADR 0025 D3).

An assistant that executes board-derived commands outside a sandbox is not a
misconfigured assistant, it is a non-conforming one (ADR 0024 D3). So this
exists for debugging and is made deliberately awkward: choosing it is not
enough. A *second*, differently-named environment variable must also be set,
so that no single copied-and-pasted line and no single stale export can quietly
remove confinement.
"""

from __future__ import annotations

import os
import subprocess
import time
from collections.abc import Mapping, Sequence
from pathlib import Path

from .base import DENY, NetworkPolicy, RunResult, Sandbox, SandboxDisabledError

CONFIRM_ENV = "COORD_MONITOR_I_ACCEPT_NO_SANDBOX"
CONFIRM_VALUE = "yes-i-understand-this-is-non-conforming"


class NoSandbox(Sandbox):
    """Runs commands with no confinement at all — only after two opt-ins."""

    name = "none"

    def __init__(self, *, scratch_dir: Path, read_roots: Sequence[Path] = ()) -> None:
        super().__init__(scratch_dir=scratch_dir, read_roots=read_roots)

    @staticmethod
    def confirmed() -> bool:
        return os.environ.get(CONFIRM_ENV, "").strip() == CONFIRM_VALUE

    def run(
        self,
        argv: Sequence[str],
        *,
        cwd: Path | None = None,
        timeout: float = 60.0,
        network: NetworkPolicy = DENY,
        env: Mapping[str, str] | None = None,
    ) -> RunResult:
        if not self.confirmed():
            raise SandboxDisabledError(
                "COORD_MONITOR_SANDBOX=none disables the confinement that ADR 0024 D3 "
                "makes doctrinal, so it refuses to run on its own. To proceed anyway, "
                f"also set {CONFIRM_ENV}={CONFIRM_VALUE}. "
                "Do not do this against a board whose content you did not author."
            )
        started = time.monotonic()
        try:
            completed = subprocess.run(  # noqa: S603 - argv vector, never a shell
                list(argv),
                cwd=str(cwd) if cwd else None,
                env=dict(env) if env is not None else None,
                capture_output=True,
                text=True,
                timeout=timeout,
                check=False,
            )
        except subprocess.TimeoutExpired:
            return RunResult(
                argv=tuple(argv),
                exit_code=124,
                stdout="",
                stderr=f"[timed out after {timeout}s]",
                duration_s=time.monotonic() - started,
                timed_out=True,
            )
        return RunResult(
            argv=tuple(argv),
            exit_code=completed.returncode,
            stdout=completed.stdout or "",
            stderr=completed.stderr or "",
            duration_s=time.monotonic() - started,
        )
