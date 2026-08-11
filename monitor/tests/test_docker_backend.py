"""The Linux backend's flags are the boundary, so assert the flags.

ADR 0025 D3 says the Docker backend ships from the start rather than later,
because sandbox-runtime is a research preview and Docker is the server path
regardless. These tests run everywhere: they assert the constructed `docker
run` argv without needing a daemon, which is what makes the Linux boundary
reviewable from a macOS laptop. A daemon-backed confinement test is marked
`docker` and skipped when there is none.
"""

from __future__ import annotations

import shutil
import subprocess
from pathlib import Path

import pytest

from coord_monitor.sandbox.base import DENY, NetworkPolicy
from coord_monitor.sandbox.docker import CONTAINER_READ_ROOT, CONTAINER_SCRATCH, DockerSandbox


@pytest.fixture
def sandbox(tmp_path: Path) -> DockerSandbox:
    repo = tmp_path / "repo"
    repo.mkdir()
    return DockerSandbox(
        scratch_dir=tmp_path / "scratch",
        image="example/coord-sandbox:test",
        read_roots=[repo],
        write_roots=[tmp_path / "state"],
        memory_mb=512,
        pids_limit=64,
        docker_bin="/usr/bin/true",  # exists everywhere; we only build argv here
    )


def _argv(sandbox: DockerSandbox, network: NetworkPolicy = DENY) -> list[str]:
    return sandbox.build_docker_argv(["coord", "whoami"], cwd=None, network=network, env=None)


class TestConfinementFlags:
    def test_container_is_disposable(self, sandbox):
        assert "--rm" in _argv(sandbox)

    def test_filesystem_is_read_only(self, sandbox):
        assert "--read-only" in _argv(sandbox)

    def test_no_network_by_default(self, sandbox):
        assert "--network=none" in _argv(sandbox)

    def test_non_root(self, sandbox):
        argv = _argv(sandbox)
        assert "--user=65534:65534" in argv
        assert "--cap-drop=ALL" in argv
        assert "--security-opt=no-new-privileges" in argv

    def test_memory_and_pid_limits(self, sandbox):
        argv = _argv(sandbox)
        assert "--memory=512m" in argv
        # Without a swap limit the memory limit is much weaker than it looks.
        assert "--memory-swap=512m" in argv
        assert "--pids-limit=64" in argv

    def test_single_writable_scratch_mount(self, sandbox, tmp_path):
        argv = _argv(sandbox)
        writable = [a for a in argv if a.startswith("--volume=") and a.endswith(":rw")]
        assert len(writable) == 2  # scratch, plus the coord state dir
        assert f"--volume={(tmp_path / 'scratch').resolve()}:{CONTAINER_SCRATCH}:rw" in argv

    def test_read_roots_are_mounted_read_only(self, sandbox, tmp_path):
        argv = _argv(sandbox)
        assert f"--volume={(tmp_path / 'repo').resolve()}:{CONTAINER_READ_ROOT}/repo:ro" in argv

    def test_tmpfs_is_noexec(self, sandbox):
        tmpfs = [a for a in _argv(sandbox) if a.startswith("--tmpfs=")]
        assert tmpfs and "noexec" in tmpfs[0] and "nosuid" in tmpfs[0]

    def test_image_precedes_the_command(self, sandbox):
        argv = _argv(sandbox)
        image_index = argv.index("example/coord-sandbox:test")
        assert argv[image_index + 1 :] == ["coord", "whoami"]


class TestNetworkPolicy:
    def test_named_network_is_used_when_configured(self, tmp_path):
        sandbox = DockerSandbox(
            scratch_dir=tmp_path / "s",
            image="i",
            network_name="coord-board-net",
            docker_bin="/usr/bin/true",
        )
        argv = sandbox.build_docker_argv(
            ["coord", "whoami"],
            cwd=None,
            network=NetworkPolicy(hosts=("board:8080",), label="board"),
            env=None,
        )
        assert "--network=coord-board-net" in argv
        assert "--network=none" not in argv

    def test_bridge_fallback_reaches_the_host_gateway(self, sandbox):
        argv = _argv(sandbox, NetworkPolicy(hosts=("localhost:8080",), label="board"))
        assert "--network=bridge" in argv
        assert "--add-host=host.docker.internal:host-gateway" in argv


def test_paths_outside_the_mounts_are_refused(sandbox):
    from coord_monitor.sandbox.base import SandboxUnavailableError

    with pytest.raises(SandboxUnavailableError):
        sandbox.container_path(Path("/etc/shadow"))


def test_scratch_paths_map_into_the_container(sandbox):
    inner = sandbox.container_path(sandbox.scratch_dir / "notes" / "a.txt")
    assert inner == f"{CONTAINER_SCRATCH}/notes/a.txt"


_HAS_DOCKER = shutil.which("docker") is not None and (
    subprocess.run(  # noqa: S603
        ["docker", "info"], capture_output=True, check=False
    ).returncode
    == 0
)


@pytest.mark.docker
@pytest.mark.skipif(not _HAS_DOCKER, reason="no Docker daemon available")
def test_real_container_has_no_network(tmp_path):
    """The same acceptance criterion as macOS, on the Linux backend."""
    sandbox = DockerSandbox(
        scratch_dir=tmp_path / "scratch", image="alpine:3.20", memory_mb=256, pids_limit=32
    )
    result = sandbox.run(["wget", "-q", "-T", "5", "-O", "-", "https://example.com"], timeout=60)
    assert result.exit_code != 0


@pytest.mark.docker
@pytest.mark.skipif(not _HAS_DOCKER, reason="no Docker daemon available")
def test_real_container_cannot_write_outside_scratch(tmp_path):
    sandbox = DockerSandbox(
        scratch_dir=tmp_path / "scratch", image="alpine:3.20", memory_mb=256, pids_limit=32
    )
    result = sandbox.run(["touch", "/etc/pwned"], timeout=60)
    assert result.exit_code != 0
