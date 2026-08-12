"""Web research, reached only by executing an allow-listed search client.

ADR 0025 D3 permits "web research through a specific allow-listed search
client", and this is that client — deliberately built the same way ``board.py``
is, and for a stronger reason.

**There is no HTTP client here, and there must never be one.** It would be easy
to argue that ADR 0025 I-1 only forbids an HTTP client for the *board*, and that
a `requests` call to a search API is a different thing. It is not, for the
purposes that matter: ``tests/test_no_http_client.py`` scans this package for
any HTTP client at all, and that single unconditional rule is what makes the
boundary auditable. A rule with an exception is a rule someone has to reason
about; a rule without one is a rule a test can check. So web access, like board
access, is a subprocess — which also means every web request inherits the
sandbox, the argv allow-list, and the timeout, rather than running in the
monitor's own process with the monitor's own privileges.

The security shape of this capability, in one place:

- **Off by default.** No client configured means no egress, which is ADR 0025
  I-3's default rather than a setting.
- **Egress is bounded to the client's own domains**, which are declared here in
  code and never come from configuration or from a model.
- **The argv is bounded** by ``allowlist.py``, because ddgr's ``--url-handler``
  and ``--proxy`` would make a search client into an execution or exfiltration
  primitive.
- **No credential is involved.** The default client needs no API key, which
  keeps ADR 0024 I-5 ("no credential other than its own board token") true
  rather than merely mostly true. A key-based client would put a secret in the
  environment of a process acting on untrusted input; see README.
- **Results are untrusted input**, exactly like board content, and more so: the
  board at least requires registration, while a search result is a stranger's
  web page. ``prompt.py`` says this to the model; this module labels every
  result so it arrives as data rather than prose.
"""

from __future__ import annotations

import dataclasses
import json
from collections.abc import Callable, Mapping, Sequence

from .allowlist import check_argv
from .config import Config
from .sandbox.base import RunResult, Sandbox, SandboxError, web_policy


class WebSearchError(RuntimeError):
    """A web search could not be performed."""


class WebSearchDisabled(WebSearchError):
    """No search client is configured, so the monitor holds no web capability."""


@dataclasses.dataclass(frozen=True)
class SearchResult:
    """One result, normalized across clients."""

    title: str
    url: str
    abstract: str

    def as_dict(self) -> dict[str, str]:
        return {"title": self.title, "url": self.url, "abstract": self.abstract}


@dataclasses.dataclass(frozen=True)
class SearchClient:
    """A supported search client: its binary, its argv, its domains, its parser.

    Adding a client is adding one of these — an additive, reviewable diff that
    states the new egress explicitly, in the same spirit as the tool registry.
    """

    name: str
    binary: str
    domains: tuple[str, ...]
    build_argv: Callable[[str, int], list[str]]
    parse: Callable[[str], list[SearchResult]]
    install_hint: str


def _ddgr_argv(query: str, count: int) -> list[str]:
    # --np so it never waits for a prompt on a pipe, --json for a parseable
    # document, --noua because a user agent is a fingerprint we have no reason
    # to send. The query is a single argv element: it is never parsed by a
    # shell, so its content cannot become another argument.
    return ["ddgr", "--json", "--np", "--noua", "-n", str(count), query]


def _ddgr_parse(stdout: str) -> list[SearchResult]:
    text = stdout.strip()
    if not text:
        return []
    payload = json.loads(text)
    if not isinstance(payload, list):
        raise WebSearchError("search client returned a document that is not a list of results")
    results = []
    for item in payload:
        if not isinstance(item, dict):
            continue
        results.append(
            SearchResult(
                title=str(item.get("title", "")).strip(),
                url=str(item.get("url", "")).strip(),
                abstract=str(item.get("abstract", "")).strip(),
            )
        )
    return results


SEARCH_CLIENTS: dict[str, SearchClient] = {
    "ddgr": SearchClient(
        name="ddgr",
        binary="ddgr",
        # ddgr's own endpoints, read from its source rather than guessed:
        # duckduckgo.com for the bang/redirect, html.duckduckgo.com for results,
        # api.duckduckgo.com for the instant answer.
        domains=("duckduckgo.com", "html.duckduckgo.com", "api.duckduckgo.com"),
        build_argv=_ddgr_argv,
        parse=_ddgr_parse,
        install_hint="uv sync --extra web",
    ),
}
"""Supported clients. The keys are the accepted values of
``COORD_MONITOR_WEB_SEARCH_CLIENT``; a name outside this dict is a
configuration error rather than an arbitrary binary to execute."""


class WebSearch:
    """Runs the configured search client inside the sandbox."""

    def __init__(self, config: Config, sandbox: Sandbox) -> None:
        self.config = config
        self.sandbox = sandbox
        self.client = resolve_client(config.web_search_client)
        self.unavailable: str | None = self._preflight()

    def _preflight(self) -> str | None:
        """Ask the sandbox once whether it can confine this capability at all.

        Without this, configuring web research under the default macOS backend
        looks like it worked and then fails on every single search. Asking at
        construction turns a recurring runtime mystery into one clear sentence
        at startup.

        Note the direction of the failure: an unsatisfiable policy makes the
        capability UNAVAILABLE, never unconfined. Failing closed is the whole
        point of the backend refusing.
        """
        if self.client is None:
            return None
        try:
            self.sandbox.check_network(web_policy(self.client.domains))
        except SandboxError as exc:
            return (
                f"the {self.sandbox.name!r} sandbox cannot confine egress to "
                f"{', '.join(self.client.domains)}: {exc}"
            )
        return None

    @property
    def enabled(self) -> bool:
        return self.client is not None and self.unavailable is None

    def describe(self) -> str:
        if self.client is None:
            return "web search: disabled (no client configured; egress stays denied)"
        if self.unavailable:
            return f"web search: CONFIGURED BUT UNAVAILABLE - {self.unavailable}"
        # Ask the backend what it enforces rather than restating what we asked
        # for. Printing the requested domain list under a backend that can only
        # scope by network would tell an operator a domain filter exists when it
        # does not, which is worse than saying nothing.
        bound = self.sandbox.describe_network(web_policy(self.client.domains))
        return f"web search: {self.client.name} ({bound})"

    def search(self, query: str, count: int | None = None) -> list[dict[str, str]]:
        """Run one search and return normalized results.

        Raises rather than returning an empty list when the capability is
        absent or the client fails: "no results" and "no web access" are
        different facts, and a model told the first when the second is true
        will report confidently that nothing exists.
        """
        if self.client is None:
            raise WebSearchDisabled(
                "Web research is not configured, so the monitor has no network egress "
                "beyond the board. Set COORD_MONITOR_WEB_SEARCH_CLIENT to enable it "
                f"(supported: {', '.join(sorted(SEARCH_CLIENTS))})."
            )
        if self.unavailable:
            raise WebSearchDisabled(
                f"Web research is configured but unavailable: {self.unavailable}. On macOS "
                "this is the default Seatbelt backend, which matches IP literals and cannot "
                "express a domain allow-list; set COORD_MONITOR_SANDBOX_SRT_IMPL=srt "
                "(and `uv sync --extra srt`) to use the filtering proxy that can."
            )

        query = query.strip()
        if not query:
            raise WebSearchError("Refused: empty search query.")
        if query.startswith("-"):
            # Otherwise the client parses the query as a flag. Rejecting is
            # better than silently rewriting what was asked for.
            raise WebSearchError("Refused: a search query may not begin with '-'.")

        limit = count or self.config.web_search_max_results
        limit = max(1, min(limit, self.config.web_search_max_results))

        argv = check_argv(self.client.build_argv(query, limit))

        try:
            result: RunResult = self.sandbox.run(
                argv,
                timeout=self.config.web_search_timeout_s,
                network=web_policy(self.client.domains),
                env=self._env(),
                cwd=self.sandbox.scratch_dir,
            )
        except SandboxError as exc:
            # The common case on macOS: the default Seatbelt backend cannot
            # express a domain allow-list and refuses to approximate one.
            raise WebSearchError(f"the sandbox refused to run the search: {exc}") from exc

        if result.timed_out:
            raise WebSearchError(f"search timed out after {self.config.web_search_timeout_s}s")
        if not result.ok:
            detail = (result.stderr or result.stdout).strip()[:300]
            # Diagnosed from the RESULT rather than by probing the host with
            # shutil.which, which would be wrong for the docker backend: there
            # the binary must exist inside the image, and the host's PATH says
            # nothing about that.
            if result.exit_code == 127 or "not found" in detail.lower():
                raise WebSearchError(
                    f"the {self.client.binary!r} binary was not found where the sandbox runs. "
                    f"Install it with `{self.client.install_hint}` (or add it to the container "
                    "image for the docker backend), or unset COORD_MONITOR_WEB_SEARCH_CLIENT."
                )
            raise WebSearchError(f"search client exited {result.exit_code}: {detail}")

        try:
            parsed = [r.as_dict() for r in self.client.parse(result.stdout)]
        except (json.JSONDecodeError, ValueError) as exc:
            raise WebSearchError(f"could not parse the search client's output: {exc}") from exc

        # ddgr exits 0 and prints `[]` when the request itself failed — a DNS
        # failure inside the sandbox looks exactly like "the web has nothing on
        # this". Reporting that as an empty result set is the specific lie this
        # class exists to avoid, so an error on stderr beats a zero exit code.
        if not parsed and _looks_like_client_error(result.stderr):
            raise WebSearchError(
                "the search client reported an error rather than an empty result set: "
                f"{result.stderr.strip()[:300]}"
            )
        return parsed

    def _env(self) -> Mapping[str, str]:
        """A minimal environment, for the same reason ``Board._env`` builds one.

        Nothing here is a secret, and that is the point: this process acts on
        untrusted input, so it gets nothing to leak. BROWSER is deliberately
        absent — ddgr consults it when deciding how to open a result, which is
        a program-execution path we do not want reachable even by accident.
        """
        return {
            "PATH": _search_path(),
            "HOME": str(self.sandbox.scratch_dir),
            "NO_COLOR": "1",
            "LANG": "C.UTF-8",
        }


def _looks_like_client_error(stderr: str) -> bool:
    """Whether the client's diagnostics indicate a failed request.

    Kept broad on purpose: a false positive costs one retry-able error message,
    while a false negative tells the model the web is empty when it never got
    there.
    """
    text = (stderr or "").lower()
    return any(
        marker in text
        for marker in ("[error]", "urlopen error", "not known", "timed out", "connection refused")
    )


def _search_path() -> str:
    import os

    return os.environ.get("PATH", "/usr/bin:/bin:/usr/local/bin:/opt/homebrew/bin")


def resolve_client(name: str | None) -> SearchClient | None:
    """Map configuration to a client definition; empty means disabled."""
    if not name:
        return None
    key = name.strip().lower()
    if key in ("", "none", "off", "disabled"):
        return None
    if key not in SEARCH_CLIENTS:
        raise WebSearchError(
            f"COORD_MONITOR_WEB_SEARCH_CLIENT={name!r} is not a supported search client. "
            f"Supported: {', '.join(sorted(SEARCH_CLIENTS))}. It is deliberately a short "
            "list rather than an arbitrary binary: each entry declares the egress it needs."
        )
    return SEARCH_CLIENTS[key]


def web_search_domains(name: str | None) -> Sequence[str]:
    """The domains a given configuration would open. Empty when disabled."""
    client = resolve_client(name)
    return client.domains if client else ()
