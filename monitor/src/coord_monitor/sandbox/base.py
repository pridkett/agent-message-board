"""Backend-neutral sandbox interface (ADR 0025 D3).

One interface: run an argv, with a working directory, a timeout, and an
*explicit* network decision. Two real implementations (``srt`` for macOS,
``docker`` for Linux) plus a deliberately awkward ``none``.

This module is also the D6 shim: if the framework's sandbox surface is renamed
underneath us, or the whole runtime is swapped for the fallback named in
ADR 0025 D1, this file and ``strands_adapter.py`` are what change — not the
tool layer and not the agent.
"""

from __future__ import annotations

import abc
import dataclasses
from collections.abc import Mapping, Sequence
from pathlib import Path


class SandboxError(RuntimeError):
    """Base class for every refusal or failure originating in the sandbox layer."""


class SandboxDisabledError(SandboxError):
    """The selected backend refuses to run (see ADR 0025 D3's ``none`` backend)."""


class SandboxUnavailableError(SandboxError):
    """The selected backend cannot operate on this machine."""


class SandboxCapabilityError(SandboxError):
    """The request is well-formed but the backend cannot confine it safely.

    Raised rather than silently widening the boundary. A backend that cannot
    express a requested network policy must fail closed.
    """


class CommandNotAllowedError(SandboxError):
    """The argv failed the allow-list, *before* the sandbox was involved."""


class SandboxTimeout(SandboxError):
    """The command exceeded its timeout and was killed."""


@dataclasses.dataclass(frozen=True)
class NetworkPolicy:
    """An explicit statement of what egress a single command may perform.

    ``DENY`` is the default everywhere (ADR 0025 I-3). Anything else is a
    named, bounded capability rather than "the assistant has the internet".
    """

    hosts: tuple[str, ...] = ()
    """Allowed ``host`` or ``host:port`` targets. Empty means no egress at all."""

    label: str = "deny"
    """Human-readable name, used in errors and telemetry."""

    def __bool__(self) -> bool:
        return bool(self.hosts)


DENY = NetworkPolicy(hosts=(), label="deny")
"""No egress. The default for every command."""


def board_policy(server_url: str) -> NetworkPolicy:
    """Egress limited to the board server itself, for ``coord`` invocations.

    ADR 0025 D2 routes all board access through the ``coord`` binary, which is
    an HTTP client; the sandbox therefore has to permit exactly one endpoint.
    Naming it here keeps that widening visible and bounded.
    """
    from urllib.parse import urlsplit

    parts = urlsplit(server_url)
    host = parts.hostname or "localhost"
    port = parts.port or (443 if parts.scheme == "https" else 80)
    return NetworkPolicy(hosts=(f"{host}:{port}",), label="board")


def web_policy(domains: Sequence[str], label: str = "web-search") -> NetworkPolicy:
    """Egress limited to a search client's own endpoints (ADR 0025 D3, I-3).

    The second and last widening of the network boundary, and deliberately a
    different shape from ``board_policy``: the board is one host:port, while a
    search client talks to a small set of DOMAINS whose addresses change. That
    difference is the whole reason web research needs the ``srt`` backend on
    macOS — a Seatbelt profile matches IP literals and cannot express "this
    domain", so the default backend fails closed rather than approximating it.

    The domains come from the client definition in ``web.py``, never from
    configuration and never from a model, so this can only ever name endpoints
    a reviewer chose.
    """
    hosts = tuple(f"{domain}:443" for domain in sorted({d.strip() for d in domains if d.strip()}))
    if not hosts:
        return DENY
    return NetworkPolicy(hosts=hosts, label=label)


@dataclasses.dataclass(frozen=True)
class RunResult:
    """The outcome of one sandboxed command."""

    argv: tuple[str, ...]
    exit_code: int
    stdout: str
    stderr: str
    duration_s: float
    timed_out: bool = False

    @property
    def ok(self) -> bool:
        return self.exit_code == 0 and not self.timed_out


class Sandbox(abc.ABC):
    """Runs an argv under confinement.

    Implementations must guarantee, for a default (``DENY``) policy:

    - no network egress;
    - no writes outside ``scratch_dir``;
    - no reads of credential material such as ``~/.ssh``.

    ``tests/test_sandbox_confinement.py`` asserts all three against whichever
    backend the host machine supports.
    """

    name: str = "sandbox"

    def __init__(self, *, scratch_dir: Path, read_roots: Sequence[Path] = ()) -> None:
        self.scratch_dir = Path(scratch_dir).resolve()
        self.scratch_dir.mkdir(parents=True, exist_ok=True)
        self.read_roots = tuple(Path(p).resolve() for p in read_roots)

    @abc.abstractmethod
    def run(
        self,
        argv: Sequence[str],
        *,
        cwd: Path | None = None,
        timeout: float = 60.0,
        network: NetworkPolicy = DENY,
        env: Mapping[str, str] | None = None,
    ) -> RunResult:
        """Execute ``argv`` under confinement and return its result.

        Never raises on a non-zero exit code — that is data. Raises
        ``SandboxError`` subclasses only when the command could not be run
        under the requested confinement.
        """

    def check_network(self, network: NetworkPolicy) -> None:
        """Raise if this backend cannot confine ``network``; return otherwise.

        Lets a caller discover at startup what it would otherwise learn on every
        attempt. The macOS Seatbelt backend cannot express a domain allow-list
        and refuses to approximate one, so a web-search policy is unsatisfiable
        there — and an operator should be told that when they configure it, not
        once per search.

        The default is permissive because "cannot confine this" is a property a
        backend must actively know about itself; a backend that has not thought
        about it will simply fail at run time, which is the safe direction.
        """
        return None

    def describe_network(self, network: NetworkPolicy) -> str:
        """Describe the bound this backend ACTUALLY enforces for ``network``.

        Separate from ``check_network`` because "can I confine this at all" and
        "what does confining it mean here" are different questions, and only the
        second is safe to print to an operator. A backend that scopes egress by
        network rather than by host must not let a caller report the requested
        host list as though it were enforced.
        """
        if not network.hosts:
            return "no egress"
        return "egress limited to " + ", ".join(network.hosts)

    def describe(self) -> str:
        return f"{self.name}(scratch={self.scratch_dir})"
