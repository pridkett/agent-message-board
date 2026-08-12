"""Linux backend: one throwaway container per command (ADR 0025 D3).

``docker run --rm --network=none --read-only``, non-root, with memory and PID
limits and a single writable scratch mount.

This is deliberately *not* the framework's own ``DockerSandbox``. That class
takes the id of an already-running container and issues ``docker exec`` into
it, which means confinement is whatever the operator happened to start the
container with, and it persists across commands. ADR 0025 D3 asks for the
opposite: the flags are the boundary, they are stated here, and a container
does not outlive the command that needed it.
"""

from __future__ import annotations

import os
import shutil
import subprocess
import time
from collections.abc import Mapping, Sequence
from pathlib import Path

from .base import (
    DENY,
    NetworkPolicy,
    RunResult,
    Sandbox,
    SandboxCapabilityError,
    SandboxUnavailableError,
)

CONTAINER_SCRATCH = "/scratch"
CONTAINER_READ_ROOT = "/mnt"


class DockerSandbox(Sandbox):
    """Run each command in a fresh, read-only, network-less container."""

    name = "docker"

    def __init__(
        self,
        *,
        scratch_dir: Path,
        image: str,
        read_roots: Sequence[Path] = (),
        write_roots: Sequence[Path] = (),
        memory_mb: int = 1024,
        pids_limit: int = 256,
        cpus: str | None = None,
        user: str = "65534:65534",
        network_name: str | None = None,
        docker_bin: str | None = None,
    ) -> None:
        super().__init__(scratch_dir=scratch_dir, read_roots=read_roots)
        self.image = image
        self.write_roots = tuple(Path(p).resolve() for p in write_roots)
        self.memory_mb = memory_mb
        self.pids_limit = pids_limit
        self.cpus = cpus
        self.user = user
        # ADR 0025 D3 denies egress by default. Reaching a board server that is
        # not on the container host needs *some* network, and Docker's unit of
        # network policy is a network, not a host. So the operator names a
        # user-defined network they have constrained (firewall rules, an
        # egress proxy) and we attach to it only for board calls. Without this
        # set, board calls on Linux fall back to the host gateway alias.
        self.network_name = network_name
        self.docker_bin = docker_bin or shutil.which("docker") or "docker"
        if not shutil.which(self.docker_bin) and not Path(self.docker_bin).exists():
            raise SandboxUnavailableError(
                "docker was not found on PATH; set COORD_MONITOR_DOCKER_BIN or "
                "COORD_MONITOR_SANDBOX=srt on macOS."
            )

    def check_network(self, network: NetworkPolicy) -> None:
        """Refuse a web-research policy unless the operator has bounded egress.

        Docker's unit of network policy is a NETWORK, not a host, so this
        backend cannot express "only these domains" the way the policy asks. For
        the board that gap is small and local — one loopback service on a
        developer machine. For web research it is the whole point of the
        capability: falling back to `--network=bridge` would hand a process that
        acts on untrusted input unrestricted egress, which is exactly what
        ADR 0025 I-3 says web access must not be.

        So the operator names a network they have constrained, and that naming
        IS the bound. Without it the capability is unavailable rather than
        unconfined.
        """
        if network.label == "web-search" and network.hosts and not self.network_name:
            raise SandboxCapabilityError(
                "the docker backend cannot restrict egress to specific domains, and without "
                "COORD_MONITOR_DOCKER_NETWORK it would fall back to --network=bridge, which "
                "is unrestricted egress for a process acting on untrusted input (ADR 0025 "
                "I-3). Name a network you have constrained to the search client's endpoints."
            )
        return None

    def describe_network(self, network: NetworkPolicy) -> str:
        """Say what docker enforces, which is a NETWORK and not a host list.

        Reporting the requested domains here would be the more dangerous kind of
        wrong: an operator reading "egress limited to duckduckgo.com" would
        reasonably believe a domain filter exists, when what exists is whatever
        they configured on the named network.
        """
        if not network.hosts:
            return "no egress (--network=none)"
        if self.network_name:
            return (
                f"egress via the {self.network_name!r} docker network — scoped to whatever "
                f"you constrained that network to, NOT to {', '.join(network.hosts)}"
            )
        return "egress via --network=bridge — unrestricted; set COORD_MONITOR_DOCKER_NETWORK"

    def container_path(self, host_path: Path) -> str:
        """Map a host path into the container's view of it."""
        host_path = Path(host_path).resolve()
        if host_path == self.scratch_dir or self.scratch_dir in host_path.parents:
            return str(Path(CONTAINER_SCRATCH) / host_path.relative_to(self.scratch_dir))
        # Write roots are mounted at their own absolute paths (see
        # build_docker_argv), so they map to themselves.
        for root in self.write_roots:
            if host_path == root or root in host_path.parents:
                return str(host_path)
        for root in self.read_roots:
            if host_path == root or root in host_path.parents:
                return str(Path(CONTAINER_READ_ROOT) / root.name / host_path.relative_to(root))
        raise SandboxUnavailableError(
            f"{host_path} is not inside the scratch directory or any configured read root, "
            "so it is not visible inside the sandbox."
        )

    def build_docker_argv(
        self,
        argv: Sequence[str],
        *,
        cwd: Path | None,
        network: NetworkPolicy,
        env: Mapping[str, str] | None,
    ) -> list[str]:
        """Return the full ``docker run`` argv. Exposed so tests can assert the flags."""
        run: list[str] = [
            self.docker_bin,
            "run",
            "--rm",
            "--read-only",
            f"--user={self.user}",
            f"--memory={self.memory_mb}m",
            # Without a swap limit equal to memory, a container can swap past
            # --memory and the limit means much less than it looks like.
            f"--memory-swap={self.memory_mb}m",
            f"--pids-limit={self.pids_limit}",
            "--cap-drop=ALL",
            "--security-opt=no-new-privileges",
        ]
        if self.cpus:
            run.append(f"--cpus={self.cpus}")

        if not network.hosts:
            run.append("--network=none")
        elif self.network_name:
            run.append(f"--network={self.network_name}")
        else:
            run.append("--network=bridge")
            run.append("--add-host=host.docker.internal:host-gateway")

        # A --read-only container still needs somewhere to put temporary files.
        run.append("--tmpfs=/tmp:rw,noexec,nosuid,size=64m")
        run.append(f"--volume={self.scratch_dir}:{CONTAINER_SCRATCH}:rw")
        # Write roots are `coord`'s config and cursor directories, and they are
        # mounted at their OWN absolute paths rather than under /scratch.
        #
        # That is not a cosmetic choice. The CLI is told where to find its
        # profile by HOME / XDG_CONFIG_HOME / --config, and those are host
        # paths (board.py builds a minimal env from the host's). Mounting the
        # state at /scratch/<name> meant the CLI looked for its profile at a
        # path that did not exist in the container and every authenticated
        # board call failed. Mounting at the identical path makes every host
        # path the caller passes valid inside, with no translation anywhere.
        for root in self.write_roots:
            run.append(f"--volume={root}:{root}:rw")
        for root in self.read_roots:
            run.append(f"--volume={root}:{CONTAINER_READ_ROOT}/{root.name}:ro")

        for key, value in (env or {}).items():
            run.append(f"--env={key}={value}")

        run.append(f"--workdir={self.container_path(cwd) if cwd else CONTAINER_SCRATCH}")
        run.append(self.image)
        run.extend(argv)
        return run

    def run(
        self,
        argv: Sequence[str],
        *,
        cwd: Path | None = None,
        timeout: float = 60.0,
        network: NetworkPolicy = DENY,
        env: Mapping[str, str] | None = None,
    ) -> RunResult:
        docker_argv = self.build_docker_argv(argv, cwd=cwd, network=network, env=env)
        started = time.monotonic()
        try:
            completed = subprocess.run(  # noqa: S603 - argv vector, never a shell
                docker_argv,
                capture_output=True,
                text=True,
                timeout=timeout,
                check=False,
                env=os.environ.copy(),
            )
        except subprocess.TimeoutExpired as exc:
            return RunResult(
                argv=tuple(argv),
                exit_code=124,
                stdout=exc.stdout.decode() if isinstance(exc.stdout, bytes) else (exc.stdout or ""),
                stderr=(
                    (exc.stderr.decode() if isinstance(exc.stderr, bytes) else (exc.stderr or ""))
                    + f"\n[timed out after {timeout}s]"
                ),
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
