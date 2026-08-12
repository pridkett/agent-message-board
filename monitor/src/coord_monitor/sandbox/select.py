"""Backend selection: explicit configuration first, platform detection second.

ADR 0025 D3. ``COORD_MONITOR_SANDBOX`` takes ``srt``, ``docker``, or ``none``.
Unset, the platform decides. ``none`` refuses to run unless a second, separate
environment variable also opts in — see ``none.py``.
"""

from __future__ import annotations

import platform
import shutil

from ..config import Config
from .base import Sandbox, SandboxUnavailableError
from .docker import DockerSandbox
from .none import NoSandbox
from .srt import SeatbeltSandbox

BACKENDS = ("srt", "docker", "none")


def detect_backend() -> str:
    """Pick a backend for this machine when configuration did not."""
    if platform.system() == "Darwin":
        return "srt"
    if shutil.which("docker"):
        return "docker"
    raise SandboxUnavailableError(
        "No sandbox backend is available: this is not macOS (srt) and docker was not "
        "found on PATH. Install Docker, or set COORD_MONITOR_SANDBOX explicitly. "
        "Running unconfined requires COORD_MONITOR_SANDBOX=none plus a second opt-in, "
        "and is non-conforming under ADR 0024 D3."
    )


def build_sandbox(config: Config) -> Sandbox:
    """Construct the configured sandbox for a run."""
    backend = config.sandbox_backend or detect_backend()
    if backend not in BACKENDS:
        raise SandboxUnavailableError(
            f"COORD_MONITOR_SANDBOX={backend!r} is not one of: {', '.join(BACKENDS)}."
        )

    scratch = config.resolved_scratch_dir
    # Both of `coord`'s state directories must be writable, and they are two
    # different places: profiles under $XDG_CONFIG_HOME/coord, cursors under
    # $XDG_STATE_HOME/coord. Only the first used to be listed, which left
    # `inbox --since-last` unable to save its position — the one piece of state
    # ADR 0025 I-5 says a run may carry.
    write_roots = (config.coord_state_dir, config.coord_cursor_dir)

    if backend == "srt":
        return SeatbeltSandbox(
            scratch_dir=scratch,
            read_roots=config.read_roots,
            write_roots=write_roots,
        )
    if backend == "docker":
        return DockerSandbox(
            scratch_dir=scratch,
            image=config.docker_image,
            read_roots=config.read_roots,
            write_roots=write_roots,
            memory_mb=config.docker_memory_mb,
            pids_limit=config.docker_pids_limit,
            cpus=config.docker_cpus,
            network_name=config.docker_network,
        )
    # `none` constructs freely; it refuses at run() time, so that the refusal
    # names the command that was about to escape confinement.
    return NoSandbox(scratch_dir=scratch, read_roots=config.read_roots)
