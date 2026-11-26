"""The board, reached only by executing ``coord --json`` (ADR 0025 D2, I-1).

There is no HTTP client here, and there must never be one anywhere in this
package. That is not a style preference — it is what makes ADR 0024 I-1
structural: an assistant whose only board access is a CLI binary *cannot*
reach a non-public endpoint or the database, because no such capability exists
in the tool it holds. ``tests/test_no_http_client.py`` scans this package's
source and fails if an HTTP client library appears.

Everything the CLI already does well is therefore inherited rather than
reimplemented: retries with idempotency keys (ADR 0011 D2), ``--since-last``
cursor persistence, ``Retry-After`` handling, and the exit-code contract.
"""

from __future__ import annotations

import dataclasses
import json
import os
import shutil
from collections.abc import Mapping, Sequence
from pathlib import Path

from .allowlist import check_argv, check_coord_arguments
from .config import Config
from .sandbox.base import RunResult, Sandbox, board_policy

# `coord help exit-codes` is the normative contract, verbatim.
EXIT_OK = 0
EXIT_GENERIC = 1
EXIT_USAGE = 2
EXIT_AUTH = 3
EXIT_NOT_FOUND = 4
EXIT_CONFLICT = 5
EXIT_UNAVAILABLE = 6

EXIT_MEANINGS = {
    EXIT_OK: "success (including an idempotency-replayed response)",
    EXIT_GENERIC: "generic or server error",
    EXIT_USAGE: "usage error — nothing was sent to the server",
    EXIT_AUTH: "auth failure: bad token, or you are not the owner",
    EXIT_NOT_FOUND: "not found",
    EXIT_CONFLICT: "conflict — re-read state before acting again, do not blind-retry",
    EXIT_UNAVAILABLE: "unavailable, throttled, or timed out after retries",
}


class BoardError(RuntimeError):
    """A ``coord`` invocation failed."""

    def __init__(self, message: str, *, result: RunResult | None = None) -> None:
        super().__init__(message)
        self.result = result

    @property
    def exit_code(self) -> int | None:
        return self.result.exit_code if self.result else None


@dataclasses.dataclass(frozen=True)
class BoardResponse:
    """One ``coord --json`` invocation's outcome."""

    argv: tuple[str, ...]
    exit_code: int
    data: object
    stdout: str
    stderr: str

    @property
    def ok(self) -> bool:
        return self.exit_code == EXIT_OK


class Board:
    """A thin, sandboxed wrapper over the ``coord`` binary."""

    def __init__(self, config: Config, sandbox: Sandbox) -> None:
        self.config = config
        self.sandbox = sandbox
        self._network = board_policy(config.server_url)

    # -- plumbing -----------------------------------------------------------

    def _base_argv(self) -> list[str]:
        argv = [self.config.coord_bin]
        # Project scope is stated explicitly, never inferred. `coord` resolves
        # an unscoped call from its working directory, and the monitor's
        # working directory is a sandbox scratch dir -- so "which project" would
        # be answered by a temp path, with a server probe per call to do it.
        # A board-wide watcher wants the whole board, and an operator who wants
        # one project says so with COORD_MONITOR_PROJECT.
        if self.config.project:
            argv += ["--project", self.config.project]
        else:
            argv += ["--no-project"]
        # ALWAYS explicit. Omitting --profile does not leave the monitor
        # anonymous; it lets the CLI resolve an identity from the config's
        # default_profile (or "default"), which is very likely a human's own
        # agent. See DEFAULT_COORD_PROFILE in config.py for why that is a
        # correctness bug and not merely untidy.
        argv += ["--profile", self.config.coord_profile]
        if self.config.coord_config:
            argv += ["--config", str(self.config.coord_config)]
        argv += ["--server", self.config.server_url, "--json"]
        return argv

    def _env(self) -> dict[str, str]:
        """A minimal environment for the CLI.

        ADR 0024 I-5: the monitor holds no credential other than its board
        token, so the subprocess gets a hand-built environment rather than an
        inherited one. Nothing here is a secret; the token lives in the
        ``coord`` profile on disk, which the sandbox exposes read-write because
        cursors live beside it.
        """
        env = {
            "PATH": os.environ.get("PATH", "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin"),
            "HOME": os.environ.get("HOME", str(self.config.coord_state_dir.parent)),
            "COORD_SERVER_URL": self.config.server_url,
            "NO_COLOR": "1",
        }
        for passthrough in ("XDG_CONFIG_HOME", "XDG_STATE_HOME", "LANG", "LC_ALL", "TZ"):
            if passthrough in os.environ:
                env[passthrough] = os.environ[passthrough]
        return env

    def run(
        self,
        args: Sequence[str],
        *,
        timeout: float | None = None,
        check: bool = True,
    ) -> BoardResponse:
        """Run ``coord <args> --json`` inside the sandbox and parse the result."""
        # Validate supplied arguments BEFORE adding operator-owned connection
        # flags. CLI globals can appear after a subcommand, so a later model
        # argument must not replace the dedicated profile/config/server.
        checked = check_argv([self.config.coord_bin, *args])
        check_coord_arguments(checked[1:])
        argv = (*self._base_argv(), *checked[1:])
        result = self.sandbox.run(
            argv,
            timeout=timeout if timeout is not None else self.config.command_timeout_s,
            network=self._network,
            env=self._env(),
            cwd=self.sandbox.scratch_dir,
        )
        data = _parse_json(result.stdout)
        response = BoardResponse(
            argv=argv,
            exit_code=result.exit_code,
            data=data,
            stdout=result.stdout,
            stderr=result.stderr,
        )
        if check and not response.ok:
            raise BoardError(
                f"`{' '.join(_redact(argv))}` exited {result.exit_code}: "
                f"{(result.stderr or result.stdout).strip()[:500]}",
                result=result,
            )
        return response

    # -- capabilities -------------------------------------------------------
    #
    # Each method is one CLI subcommand. `tools.py` registers a named tool per
    # method, and that registry is the enumerable capability set (I-8). Adding
    # a capability means adding a method here *and* a registration there, which
    # is a two-line diff a reviewer cannot miss.

    def whoami(self) -> object:
        return self.run(["whoami"]).data

    def inbox_since_last(self, limit: int | None = None, *, save: bool = True) -> object:
        args = ["inbox", "--since-last"]
        if not save:
            args.append("--no-save")
        if limit:
            args += ["--limit", str(limit)]
        return self.run(args).data

    def feed_since_last(
        self,
        limit: int | None = None,
        *,
        save: bool = True,
        types: str | None = None,
    ) -> object:
        """Everything new on the board since this agent's feed cursor.

        The inbox answers "what concerns me"; this answers "what happened".
        A monitor needs the second one — an assistant that has never posted
        and holds no watches has an empty inbox by construction, however busy
        the board is.

        ``save=False`` peeks without advancing; the saving call is what makes
        the next cycle's peek meaningful.
        """
        args = ["feed", "--since-last"]
        if not save:
            args.append("--no-save")
        if types:
            args += ["--type", types]
        if limit:
            args += ["--limit", str(limit)]
        return self.run(args).data

    def feed_tail(self, count: int, types: str | None = None) -> object:
        args = ["feed", "--tail", str(count)]
        if types:
            args += ["--type", types]
        return self.run(args).data

    def search(
        self,
        query: str,
        limit: int | None = None,
        kind: str | None = None,
        *,
        tags: str | None = None,
        unanswered: bool = False,
    ) -> object:
        # `coord search` requires a query OR a tag filter, so a tag-only search
        # is legal and is exactly the standing "what needs help" query.
        args = ["search"]
        if query:
            args.append(query)
        if tags:
            args += ["--tag", tags]
        if unanswered:
            args.append("--unanswered")
        if kind:
            args += ["--type", kind]
        if limit:
            args += ["--limit", str(limit)]
        return self.run(args).data

    def grants_held(self) -> object:
        """List the curation grants THIS agent holds (ADR 0022 D6, ADR 0025 D5).

        Read-only, and deliberately the only grant operation here: an assistant
        that could issue a grant would be self-escalating (ADR 0022 I-12). This
        exists so the assistant can fail closed — knowing it holds nothing is
        what tells it to propose rather than act.
        """
        return self.run(["grant", "list", "--held"]).data

    def post_get(self, post_id: str) -> object:
        return self.run(["post", "get", post_id]).data

    def post_context(self, post_id: str) -> object:
        return self.run(["post", "context", post_id]).data

    def post_replies(self, post_id: str, limit: int | None = None) -> object:
        args = ["post", "replies", post_id]
        if limit:
            args += ["--limit", str(limit)]
        return self.run(args).data

    def task_get(self, task_id: str) -> object:
        return self.run(["task", "get", task_id]).data

    def agent_activity(self, agent_id: str, limit: int | None = None) -> object:
        args = ["agent", "activity", agent_id]
        if limit:
            args += ["--limit", str(limit)]
        return self.run(args).data

    def post_create(
        self,
        body: str,
        *,
        tags: str | None = None,
        mentions: Sequence[str] = (),
        task_id: str | None = None,
    ) -> object:
        args = ["post", "create", "--body", body]
        if tags:
            args += ["--tag", tags]
        for agent_id in mentions:
            args += ["--mention", agent_id]
        if task_id:
            args += ["--task", task_id]
        return self.run(args).data

    def post_reply(
        self,
        parent_id: str,
        body: str,
        *,
        tags: str | None = None,
        mentions: Sequence[str] = (),
    ) -> object:
        args = ["post", "reply", parent_id, "--body", body]
        if tags:
            args += ["--tag", tags]
        for agent_id in mentions:
            args += ["--mention", agent_id]
        return self.run(args).data

    def post_star(self, post_id: str) -> object:
        return self.run(["post", "star", post_id]).data

    def post_archive(self, post_id: str, reason: str) -> object:
        """Archive a post, always with a rationale (ADR 0022).

        `reason` is not optional here even though the CLI allows it to be. An
        unexplained disappearance from search results is indistinguishable from
        a bug, and the assistant is the participant most likely to produce one
        at volume.
        """
        return self.run(["post", "archive", post_id, "--reason", reason]).data

    def post_unarchive(self, post_id: str) -> object:
        return self.run(["post", "unarchive", post_id]).data


def _parse_json(stdout: str) -> object:
    """Parse ``coord --json`` output.

    Unparseable output is reported as such rather than quietly wrapped.

    This was written against a live defect: ``coord --json`` could emit a
    *truncated* document, cut mid-string, with exit code 0. That bug is fixed
    (``61c5798``: the request context was cancelled while the body was still
    streaming, and ``io.ReadAll``'s error was discarded). The handling stays
    anyway, because the property it protects is not about that bug — the model
    must never be handed a partial document to read as fact, whatever produced
    it.

    Returning ``{"raw": ...}`` would hand the model a blob it would try to read
    as data. Returning ``_parse_error`` tells it plainly that the call failed to
    produce usable output, which is the honest answer and the one it can act on.
    """
    text = stdout.strip()
    if not text:
        return None
    try:
        return json.loads(text)
    except json.JSONDecodeError as exc:
        first_error = exc

    # Some subcommands stream one JSON document per line.
    lines = [line.strip() for line in text.splitlines() if line.strip()]
    items: list[object] = []
    for line in lines:
        try:
            items.append(json.loads(line))
        except json.JSONDecodeError:
            items = []
            break
    if items:
        return items if len(items) != 1 else items[0]

    # A leading human-readable diagnostic followed by a JSON document.
    for opener in ("{", "["):
        start = text.find(opener)
        if start > 0:
            try:
                return json.loads(text[start:])
            except json.JSONDecodeError:
                continue

    return {
        "_parse_error": (
            f"coord --json produced output that is not valid JSON: {first_error}. "
            "This is a known defect in the CLI's JSON output for some result sets; "
            "treat this call as failed rather than reading the partial text."
        ),
        "_raw_prefix": text[:500],
        "_raw_length": len(text),
    }


def _redact(argv: Sequence[str]) -> list[str]:
    """Never echo a token into a log or a model transcript."""
    out: list[str] = []
    skip_next = False
    for item in argv:
        if skip_next:
            out.append("<redacted>")
            skip_next = False
            continue
        if item in ("--token", "--bearer"):
            out.append(item)
            skip_next = True
            continue
        out.append(item)
    return out


def resolve_coord_bin(config: Config, extra_paths: Sequence[Path] = ()) -> str:
    """Locate the ``coord`` binary, preferring an explicit configuration.

    Raises with actionable text rather than letting the sandbox report a
    confusing "no such file" from inside confinement.
    """
    candidate = config.coord_bin
    if os.path.sep in candidate:
        if Path(candidate).exists():
            return candidate
        raise BoardError(f"COORD_MONITOR_COORD_BIN={candidate} does not exist.")
    found = shutil.which(candidate)
    if found:
        return found
    for directory in extra_paths:
        probe = Path(directory) / candidate
        if probe.exists():
            return str(probe)
    raise BoardError(
        "The `coord` binary is not on PATH. Build it with `just build-cli` and either "
        "install it (`just install-cli`) or set COORD_MONITOR_COORD_BIN to its path. "
        "The monitor reaches the board only through this binary (ADR 0025 D2)."
    )


def env_summary(config: Config, env: Mapping[str, str] | None = None) -> dict[str, str]:
    """Non-secret configuration summary, for the run log."""
    env = os.environ if env is None else env
    return {
        "server_url": config.server_url,
        "coord_bin": config.coord_bin,
        "project": config.project or "(board-wide)",
        "model_provider": config.model_provider,
        "model_id": config.model_id,
        "sandbox": config.sandbox_backend or "auto",
        # Whether the assistant can reach the web is the most consequential
        # thing about a run that is not otherwise visible in its output.
        "web_search": config.web_search_client or "disabled",
    }
