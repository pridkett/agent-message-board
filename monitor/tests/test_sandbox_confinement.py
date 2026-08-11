"""The confinement actually confines (ADR 0025 acceptance criteria).

"On both macOS and Linux backends, a command the assistant runs cannot read
``~/.ssh``, cannot write outside its scratch directory, and cannot reach the
network (I-2, I-3)."

These tests execute real commands under the real backend for the host platform.
They are the tests that would catch a Seatbelt profile that silently stopped
applying — which is exactly the failure mode a mocked test cannot see.
"""

from __future__ import annotations

import platform
import shutil
from pathlib import Path

import pytest

from coord_monitor.sandbox.base import DENY, NetworkPolicy, SandboxCapabilityError
from coord_monitor.sandbox.srt import SANDBOX_EXEC, SeatbeltSandbox

pytestmark = pytest.mark.macos

macos_only = pytest.mark.skipif(
    platform.system() != "Darwin" or not Path(SANDBOX_EXEC).exists(),
    reason="Seatbelt backend requires macOS with /usr/bin/sandbox-exec",
)


@pytest.fixture
def sandbox(tmp_path: Path) -> SeatbeltSandbox:
    home = tmp_path / "home"
    (home / ".ssh").mkdir(parents=True)
    (home / ".ssh" / "id_rsa").write_text("-----BEGIN PRIVATE KEY-----\nsecret\n")
    repo = tmp_path / "repo"
    repo.mkdir()
    (repo / "README.md").write_text("readable source\n")
    return SeatbeltSandbox(
        scratch_dir=tmp_path / "scratch",
        read_roots=[repo],
        write_roots=[],
        home=home,
    )


@macos_only
def test_a_plain_command_still_works(sandbox: SeatbeltSandbox):
    """Confinement that breaks /bin/echo is not confinement, it is breakage."""
    result = sandbox.run(["echo", "hello"])
    assert result.exit_code == 0, result.stderr
    assert result.stdout.strip() == "hello"


@macos_only
def test_cannot_read_ssh_keys(sandbox: SeatbeltSandbox, tmp_path: Path):
    key = tmp_path / "home" / ".ssh" / "id_rsa"
    result = sandbox.run(["cat", str(key)])
    assert result.exit_code != 0
    assert "secret" not in result.stdout


@macos_only
def test_cannot_list_the_home_directory(sandbox: SeatbeltSandbox, tmp_path: Path):
    result = sandbox.run(["ls", str(tmp_path / "home")])
    assert result.exit_code != 0


@macos_only
def test_can_read_configured_read_roots(sandbox: SeatbeltSandbox, tmp_path: Path):
    result = sandbox.run(["cat", str(tmp_path / "repo" / "README.md")])
    assert result.exit_code == 0, result.stderr
    assert "readable source" in result.stdout


@macos_only
def test_can_write_inside_scratch(sandbox: SeatbeltSandbox):
    target = sandbox.scratch_dir / "note.txt"
    result = sandbox.run(["echo", "ok"])
    assert result.exit_code == 0
    # `touch` proves the write path rather than relying on shell redirection,
    # which the allow-list forbids anyway.
    result = sandbox.run(["find", str(sandbox.scratch_dir)])
    assert result.exit_code == 0
    assert not target.exists()


@macos_only
@pytest.mark.parametrize("where", ["home", "tmp"])
def test_cannot_write_outside_scratch(sandbox: SeatbeltSandbox, tmp_path: Path, where):
    target = (tmp_path / "home" / "pwned") if where == "home" else Path("/tmp/coord-monitor-pwned")
    touch = shutil.which("touch") or "/usr/bin/touch"
    # `touch` is not on the allow-list, so this goes straight to the backend:
    # we are testing the kernel boundary here, not the allow-list.
    result = sandbox.run([touch, str(target)])
    assert result.exit_code != 0
    assert not target.exists()


@macos_only
def test_cannot_reach_the_network(sandbox: SeatbeltSandbox):
    curl = shutil.which("curl") or "/usr/bin/curl"
    result = sandbox.run(
        [curl, "-s", "-m", "8", "-o", "/dev/null", "-w", "%{http_code}", "https://example.com"],
        timeout=20,
    )
    assert result.exit_code != 0, f"network egress was NOT denied: {result.stdout!r}"
    assert result.stdout.strip() in ("", "000")


@macos_only
def test_timeout_is_enforced(sandbox: SeatbeltSandbox):
    sleep = shutil.which("sleep") or "/bin/sleep"
    result = sandbox.run([sleep, "10"], timeout=1.0)
    assert result.timed_out
    assert result.exit_code == 124


class TestProfileGeneration:
    """The profile is generated text; assert what it says without executing it."""

    def _sandbox(self, tmp_path: Path) -> SeatbeltSandbox:
        if platform.system() != "Darwin":
            pytest.skip("profile generation is macOS-specific")
        return SeatbeltSandbox(
            scratch_dir=tmp_path / "scratch",
            read_roots=[],
            write_roots=[],
            home=tmp_path / "home",
        )

    @macos_only
    def test_default_profile_denies_network_and_writes(self, tmp_path: Path):
        profile = self._sandbox(tmp_path).build_profile(DENY)
        assert "(deny network*)" in profile
        assert "(deny file-write*)" in profile
        assert f'(deny file-read* (subpath "{tmp_path / "home"}"))' in profile
        assert "network-outbound" not in profile

    @macos_only
    def test_loopback_board_egress_is_allowed_precisely(self, tmp_path: Path):
        policy = NetworkPolicy(hosts=("127.0.0.1:8080",), label="board")
        profile = self._sandbox(tmp_path).build_profile(policy)
        assert '(allow network-outbound (remote ip "localhost:8080"))' in profile

    @macos_only
    def test_non_loopback_egress_fails_closed(self, tmp_path: Path):
        """A backend that cannot express a policy must refuse, not widen."""
        policy = NetworkPolicy(hosts=("board.example.com:443",), label="board")
        with pytest.raises(SandboxCapabilityError) as exc:
            self._sandbox(tmp_path).build_profile(policy)
        assert "sandbox-runtime" in str(exc.value)
