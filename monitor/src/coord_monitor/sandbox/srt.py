"""macOS backend: Seatbelt confinement (ADR 0025 D3).

ADR 0025 D3 names Anthropic's ``sandbox-runtime`` as the macOS backend. That
package is a research preview, and the ADR says so; it also requires Python
>=3.11 while this package targets >=3.10. So this backend has two
implementations of the same Seatbelt mechanism, selected by
``COORD_MONITOR_SANDBOX_SRT_IMPL``:

``seatbelt`` (default)
    Drive ``/usr/bin/sandbox-exec`` directly with a profile generated per run.
    No third-party dependency, no research preview in the security path, and
    the profile is right here to be read.

``srt``
    Shell out to ``sandbox-runtime``'s ``srt-py`` CLI. Needed when the board
    server is not on loopback, or when web research is enabled, because
    ``srt`` runs a filtering proxy and can therefore allow-list *domains* —
    something a Seatbelt profile cannot express.

Both deny network egress and deny writes outside the scratch directory by
default; both deny reads of the operator's home directory except for
explicitly configured read roots, which is what keeps ``~/.ssh`` unreadable
(ADR 0025 acceptance criteria).
"""

from __future__ import annotations

import ipaddress
import json
import os
import platform
import shutil
import socket
import subprocess
import tempfile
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

SANDBOX_EXEC = "/usr/bin/sandbox-exec"

# Writable device nodes. A confined process still needs to discard output and
# talk to its own tty; nothing here is a filesystem escape.
_WRITABLE_DEVICES = (
    '(literal "/dev/null")',
    '(literal "/dev/zero")',
    '(literal "/dev/stdout")',
    '(literal "/dev/stderr")',
    '(literal "/dev/tty")',
    '(literal "/dev/dtracehelper")',
    '(regex #"^/dev/fd/[0-9]+$")',
    '(regex #"^/dev/ttys[0-9]*$")',
)


def _external_proxy_port() -> int | None:
    """Port of a filtering proxy the operator runs, or None.

    The one arrangement sandbox-runtime 0.2.0 wires up end to end (see
    SeatbeltSandbox._check_srt_can_route).

    Validated here rather than at the point of use: an unparseable value used to
    reach ``int()`` while building the settings file and surface as a bare
    ValueError from inside the sandbox layer, which reads as an internal error
    rather than as the configuration mistake it is.
    """
    raw = os.environ.get("COORD_MONITOR_SRT_HTTP_PROXY_PORT", "").strip()
    if not raw:
        return None
    if not raw.isdigit() or not (1 <= int(raw) <= 65535):
        raise SandboxUnavailableError(
            f"COORD_MONITOR_SRT_HTTP_PROXY_PORT={raw!r} is not a TCP port. "
            "Set it to the port number of a filtering proxy you run (1-65535), or unset "
            "it to leave web research unavailable under this backend."
        )
    return int(raw)


def _sb_string(value: str) -> str:
    """Quote a path for a Seatbelt profile (TinyScheme string literal)."""
    return '"' + value.replace("\\", "\\\\").replace('"', '\\"') + '"'


def _is_loopback(host: str) -> bool:
    try:
        return ipaddress.ip_address(host).is_loopback
    except ValueError:
        pass
    if host in ("localhost", "localhost.localdomain"):
        return True
    try:
        infos = socket.getaddrinfo(host, None)
    except OSError:
        return False
    return bool(infos) and all(ipaddress.ip_address(info[4][0]).is_loopback for info in infos)


class SeatbeltSandbox(Sandbox):
    """Confine a command with a generated Seatbelt profile.

    The profile is deliberately written as "allow, then subtract". A
    deny-by-default Seatbelt profile needs a long and version-sensitive list of
    Mach and sysctl allowances just to let ``/bin/echo`` start, and a profile
    that is fragile across macOS releases is a worse security control than a
    short one whose subtractions can be read in ten seconds. What is subtracted
    is exactly the boundary ADR 0025 requires: all network, all writes, and all
    reads of the operator's home.
    """

    name = "srt"

    def __init__(
        self,
        *,
        scratch_dir: Path,
        read_roots: Sequence[Path] = (),
        write_roots: Sequence[Path] = (),
        home: Path | None = None,
    ) -> None:
        super().__init__(scratch_dir=scratch_dir, read_roots=read_roots)
        self.write_roots = tuple(Path(p).resolve() for p in write_roots)
        self.home = Path(home or os.path.expanduser("~")).resolve()
        if platform.system() != "Darwin":
            raise SandboxUnavailableError(
                "The srt backend is macOS-only; use COORD_MONITOR_SANDBOX=docker on Linux."
            )
        if not Path(SANDBOX_EXEC).exists():
            raise SandboxUnavailableError(f"{SANDBOX_EXEC} not found; cannot confine commands.")

    def build_profile(self, network: NetworkPolicy = DENY) -> str:
        """Return the Seatbelt profile text for a given network policy.

        Exposed for tests and for review: an operator should be able to print
        exactly what confinement a run will get.
        """
        lines = ["(version 1)", "(allow default)"]

        # --- network -------------------------------------------------------
        lines.append("(deny network*)")
        # Unix sockets are not egress; denying them breaks DNS-free local IPC
        # that ordinary utilities rely on.
        lines.append("(allow network* (remote unix-socket))")
        lines.append("(allow network* (local unix-socket))")
        for host_port in network.hosts:
            host, _, port = host_port.rpartition(":")
            if not host:
                raise SandboxCapabilityError(f"Network target {host_port!r} must be host:port.")
            if not _is_loopback(host):
                raise SandboxCapabilityError(
                    f"The Seatbelt implementation can only allow loopback egress, and "
                    f"{host!r} is not loopback. A Seatbelt profile matches IP literals, not "
                    f"domains, so allowing this host safely needs the filtering proxy in "
                    f"sandbox-runtime: set COORD_MONITOR_SANDBOX_SRT_IMPL=srt and install the "
                    f"'srt' extra."
                )
            lines.append(f'(allow network-outbound (remote ip "localhost:{port}"))')

        # --- writes: deny everything, then re-allow scratch ----------------
        lines.append("(deny file-write*)")
        allow_write = [_sb_string(str(self.scratch_dir))]
        allow_write += [_sb_string(str(p)) for p in self.write_roots]
        lines.append(
            "(allow file-write* "
            + " ".join(f"(subpath {p})" for p in allow_write)
            + " "
            + " ".join(_WRITABLE_DEVICES)
            + ")"
        )

        # --- reads: the home directory is off-limits except read roots -----
        # This is what makes ~/.ssh, ~/.aws, ~/.config and every other
        # credential store unreadable (ADR 0024 D3, I-5) without having to
        # enumerate them.
        lines.append(f"(deny file-read* (subpath {_sb_string(str(self.home))}))")
        readable = [self.scratch_dir, *self.write_roots, *self.read_roots]
        if readable:
            lines.append(
                "(allow file-read* "
                + " ".join(f"(subpath {_sb_string(str(p))})" for p in readable)
                + ")"
            )
        return "\n".join(lines) + "\n"

    def check_network(self, network: NetworkPolicy) -> None:
        """Report up front whether this implementation can confine ``network``.

        `srt` runs a filtering proxy and allow-lists domains, so it can confine
        anything we ask for. The default Seatbelt implementation matches IP
        literals, so a domain policy is unsatisfiable — and building the profile
        is exactly the check, so this asks for one and lets it refuse.
        """
        impl = os.environ.get("COORD_MONITOR_SANDBOX_SRT_IMPL", "seatbelt").strip().lower()
        if impl == "srt":
            self._check_srt_can_route(network)
            return None
        self.build_profile(network)
        return None

    def _check_srt_can_route(self, network: NetworkPolicy) -> None:
        """sandbox-runtime 0.2.0 cannot give a child ANY egress on its own.

        This applies to every network policy, not only web research. Verified
        against a running board: `coord whoami` under this implementation exits
        6 (unavailable) because the CLI cannot reach even a loopback server. So
        the implementation ADR 0025 D3 names for "a board server that is not on
        loopback, or web research" currently supports neither.

        Verified against the installed package rather than inferred: its runner
        starts HTTP and SOCKS proxies on ephemeral ports, but
        ``generate_proxy_env_vars`` is called with the CONFIGURED ports, which
        are the "use an external proxy instead of starting one" settings and are
        normally unset. With both None it returns no proxy variables at all, and
        the macOS profile then computes ``has_network = False``. The child gets
        no proxy to talk to and no direct network either, so every request fails
        DNS resolution.

        The failure is quiet in the worst way: a search client exits 0 with an
        empty result set, which reads as "the web has nothing on this".

        So an egress policy is refused unless an external proxy port is
        configured, which is the one arrangement 0.2.0 does wire up. ADR 0025 D3
        chose sandbox-runtime for exactly this capability and called it a
        research preview that "may change or disappear"; this is that risk
        arriving, and it fails closed.
        """
        if not network.hosts:
            return
        # Via the validated helper, so a malformed port is reported here — at
        # preflight, naming the variable — rather than as a ValueError from
        # inside the settings builder on the first command that needs egress.
        if _external_proxy_port() is not None:
            return
        raise SandboxCapabilityError(
            f"COORD_MONITOR_SANDBOX_SRT_IMPL=srt cannot give a sandboxed command egress to "
            f"{', '.join(network.hosts)}. sandbox-runtime 0.2.0 does not hand the child the "
            "proxy it starts: it exports HTTP_PROXY only when an EXTERNAL proxy port is "
            "configured, so the child gets no proxy and no direct network, and requests fail "
            "DNS resolution. This affects board calls as much as web research. Either set "
            "COORD_MONITOR_SRT_HTTP_PROXY_PORT to a filtering proxy you run, or unset "
            "COORD_MONITOR_SANDBOX_SRT_IMPL to use the built-in Seatbelt implementation "
            "(which reaches a loopback board fine, but cannot allow-list domains)."
        )

    def run(
        self,
        argv: Sequence[str],
        *,
        cwd: Path | None = None,
        timeout: float = 60.0,
        network: NetworkPolicy = DENY,
        env: Mapping[str, str] | None = None,
    ) -> RunResult:
        impl = os.environ.get("COORD_MONITOR_SANDBOX_SRT_IMPL", "seatbelt").strip().lower()
        if impl == "srt":
            # Refuse at the point of use, not just at startup preflight. Board
            # calls never go through check_network, so without this a command
            # needing egress fails as an opaque exit 6 from `coord` — which
            # looks like the server is down rather than like the sandbox never
            # gave the process a network.
            self._check_srt_can_route(network)
            return self._run_srt(argv, cwd=cwd, timeout=timeout, network=network, env=env)
        if impl != "seatbelt":
            raise SandboxUnavailableError(
                f"COORD_MONITOR_SANDBOX_SRT_IMPL={impl!r} is not one of: seatbelt, srt."
            )
        return self._run_seatbelt(argv, cwd=cwd, timeout=timeout, network=network, env=env)

    # -- implementations ----------------------------------------------------

    def _run_seatbelt(
        self,
        argv: Sequence[str],
        *,
        cwd: Path | None,
        timeout: float,
        network: NetworkPolicy,
        env: Mapping[str, str] | None,
    ) -> RunResult:
        profile = self.build_profile(network)
        with tempfile.NamedTemporaryFile(
            "w", suffix=".sb", dir=self.scratch_dir, delete=False
        ) as handle:
            handle.write(profile)
            profile_path = handle.name
        try:
            wrapped = [SANDBOX_EXEC, "-f", profile_path, *argv]
            return _spawn(wrapped, argv, cwd=cwd, timeout=timeout, env=env)
        finally:
            try:
                os.unlink(profile_path)
            except OSError:
                pass

    def _run_srt(
        self,
        argv: Sequence[str],
        *,
        cwd: Path | None,
        timeout: float,
        network: NetworkPolicy,
        env: Mapping[str, str] | None,
    ) -> RunResult:
        binary = (
            os.environ.get("COORD_MONITOR_SRT_BIN") or shutil.which("srt-py") or shutil.which("srt")
        )
        if not binary:
            raise SandboxUnavailableError(
                "COORD_MONITOR_SANDBOX_SRT_IMPL=srt but neither srt-py nor srt is on PATH. "
                "Install the 'srt' extra (uv sync --extra srt) or unset the variable to use "
                "the built-in Seatbelt implementation."
            )
        settings = {
            "network": {
                # srt allow-lists *domains*; bare host:port is not its format.
                "allowed_domains": sorted({h.rpartition(":")[0] for h in network.hosts if h}),
                "denied_domains": [],
                "allow_local_binding": False,
                # Naming an external proxy port is what makes 0.2.0 export
                # HTTP_PROXY to the child at all; see _check_srt_can_route.
                **(
                    {"http_proxy_port": proxy_port}
                    if network.hosts and (proxy_port := _external_proxy_port())
                    else {}
                ),
            },
            "filesystem": {
                "deny_read": [str(self.home)],
                "allow_write": [str(self.scratch_dir), *[str(p) for p in self.write_roots]],
                "deny_write": [],
            },
        }
        with tempfile.NamedTemporaryFile(
            "w", suffix=".json", dir=self.scratch_dir, delete=False
        ) as handle:
            json.dump(settings, handle)
            settings_path = handle.name
        try:
            wrapped = [binary, "--settings", settings_path, *argv]
            return _spawn(wrapped, argv, cwd=cwd, timeout=timeout, env=env)
        finally:
            try:
                os.unlink(settings_path)
            except OSError:
                pass


def _spawn(
    wrapped: Sequence[str],
    original_argv: Sequence[str],
    *,
    cwd: Path | None,
    timeout: float,
    env: Mapping[str, str] | None,
) -> RunResult:
    started = time.monotonic()
    try:
        completed = subprocess.run(  # noqa: S603 - argv vector, never a shell
            list(wrapped),
            cwd=str(cwd) if cwd else None,
            env=dict(env) if env is not None else None,
            capture_output=True,
            text=True,
            timeout=timeout,
            check=False,
        )
    except subprocess.TimeoutExpired as exc:
        return RunResult(
            argv=tuple(original_argv),
            exit_code=124,
            stdout=_decode(exc.stdout),
            stderr=_decode(exc.stderr) + f"\n[timed out after {timeout}s]",
            duration_s=time.monotonic() - started,
            timed_out=True,
        )
    return RunResult(
        argv=tuple(original_argv),
        exit_code=completed.returncode,
        stdout=completed.stdout or "",
        stderr=completed.stderr or "",
        duration_s=time.monotonic() - started,
    )


def _decode(value: object) -> str:
    if value is None:
        return ""
    if isinstance(value, bytes):
        return value.decode("utf-8", "replace")
    return str(value)
