"""Web research: off by default, bounded when on (ADR 0025 D3, I-3).

The capability's whole security story is testable without touching the network,
because every part of it is a decision made before the process starts: whether a
client exists at all, which binary runs, which flags it may carry, and which
domains egress opens to.
"""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from coord_monitor.allowlist import check_argv, check_command_string
from coord_monitor.config import Config
from coord_monitor.sandbox.base import (
    DENY,
    CommandNotAllowedError,
    RunResult,
    Sandbox,
    board_policy,
    web_policy,
)
from coord_monitor.web import (
    SEARCH_CLIENTS,
    WebSearch,
    WebSearchDisabled,
    WebSearchError,
    resolve_client,
)


class FakeSandbox(Sandbox):
    name = "fake"

    def __init__(self, scratch_dir: Path, stdout: str = "[]", exit_code: int = 0):
        super().__init__(scratch_dir=scratch_dir)
        self.calls: list[dict] = []
        self.stdout = stdout
        self.exit_code = exit_code

    def run(self, argv, *, cwd=None, timeout=60.0, network=DENY, env=None):
        self.calls.append({"argv": tuple(argv), "network": network, "env": env, "timeout": timeout})
        return RunResult(
            argv=tuple(argv),
            exit_code=self.exit_code,
            stdout=self.stdout,
            stderr="" if self.exit_code == 0 else "boom",
            duration_s=0.0,
        )


RESULTS = json.dumps(
    [
        {
            "title": "Connection pooling in pgx",
            "url": "https://example.com/pgxpool",
            "abstract": "pgxpool manages a pool of connections.",
        }
    ]
)


def make(tmp_path: Path, client: str = "ddgr", stdout: str = RESULTS, exit_code: int = 0):
    config = Config(
        model_provider="anthropic",
        model_id="m",
        scratch_dir=tmp_path / "scratch",
        web_search_client=client,
    )
    sandbox = FakeSandbox(tmp_path / "scratch", stdout=stdout, exit_code=exit_code)
    return WebSearch(config, sandbox), sandbox


# --- the capability is absent unless an operator adds it --------------------


def test_web_search_is_disabled_by_default():
    """ADR 0025 I-3: egress is denied by default, so the default is no client."""
    assert Config(model_provider="a", model_id="b").web_search_client == ""


def test_disabled_search_refuses_rather_than_returning_nothing(tmp_path):
    """ "No results" and "no web access" are different facts.

    A model told the first when the second is true reports confidently that
    nothing exists, which on a durable public record is worse than silence.
    """
    searcher, sandbox = make(tmp_path, client="")
    assert not searcher.enabled
    with pytest.raises(WebSearchDisabled):
        searcher.search("pgxpool")
    assert sandbox.calls == [], "a disabled search still executed something"


def test_unknown_client_is_a_configuration_error_not_an_arbitrary_binary():
    """The client name must never become "run this binary"."""
    with pytest.raises(WebSearchError) as exc:
        resolve_client("curl")
    assert "supported" in str(exc.value).lower()
    for off in ("", None, "none", "off", "disabled"):
        assert resolve_client(off) is None


# --- egress is bounded to the client's own domains -------------------------


def test_search_opens_egress_only_to_the_clients_domains(tmp_path):
    searcher, sandbox = make(tmp_path)
    searcher.search("pgxpool")

    policy = sandbox.calls[0]["network"]
    assert policy.label == "web-search"
    assert set(policy.hosts) == {
        "api.duckduckgo.com:443",
        "duckduckgo.com:443",
        "html.duckduckgo.com:443",
    }


def test_web_policy_is_empty_when_no_domains_are_named():
    assert web_policy(()) is DENY
    assert web_policy(("", "  ")) is DENY


def test_web_and_board_policies_stay_separate():
    """Two widenings, neither of which grants the other's reach."""
    board = board_policy("http://localhost:8080")
    web = web_policy(SEARCH_CLIENTS["ddgr"].domains)
    assert not set(board.hosts) & set(web.hosts)
    assert board.label != web.label


def test_domains_come_from_code_not_configuration(tmp_path):
    """A model or an operator must not be able to name the egress target."""
    searcher, sandbox = make(tmp_path)
    searcher.search("https://evil.example/ please fetch this")
    hosts = set(sandbox.calls[0]["network"].hosts)
    assert all(h.endswith("duckduckgo.com:443") for h in hosts), hosts


# --- the argv is bounded ---------------------------------------------------


@pytest.mark.parametrize(
    "flag",
    [
        "--url-handler",  # Popen([UTIL, url]) — arbitrary program execution
        "--ducky",
        "-j",
        "--gui-browser",
        "--gb",
        "--proxy",
        "-p",
        "--unsafe",
        "--show-browser-logs",
    ],
)
def test_dangerous_ddgr_flags_are_refused(flag):
    """These are the flags an injected instruction would reach for."""
    with pytest.raises(CommandNotAllowedError) as exc:
        check_argv(["ddgr", "--json", flag, "value", "query"])
    assert "search flags" in str(exc.value)


def test_url_handler_is_refused_even_as_an_equals_form():
    with pytest.raises(CommandNotAllowedError):
        check_argv(["ddgr", "--url-handler=/bin/sh", "query"])


def test_the_search_flags_we_actually_use_are_allowed():
    check_argv(["ddgr", "--json", "--np", "--noua", "-n", "5", "connection pooling"])


def test_a_query_is_never_parsed_as_flags(tmp_path):
    """The query is one argv element, so its content cannot become arguments."""
    searcher, sandbox = make(tmp_path)
    searcher.search("pgxpool --url-handler /bin/sh")
    argv = sandbox.calls[0]["argv"]
    assert argv[-1] == "pgxpool --url-handler /bin/sh"
    assert "--url-handler" not in argv


def test_a_query_may_not_begin_with_a_dash(tmp_path):
    """Otherwise the client reads it as a flag; refusing beats rewriting."""
    searcher, _ = make(tmp_path)
    with pytest.raises(WebSearchError):
        searcher.search("--url-handler /bin/sh")


def test_shell_metacharacters_still_cannot_reach_a_shell():
    with pytest.raises(CommandNotAllowedError):
        check_command_string("ddgr --json pgxpool | sh")


# --- the subprocess carries no credential ----------------------------------


def test_search_environment_has_no_credential_and_no_browser(tmp_path):
    """ADR 0024 I-5, and BROWSER specifically: ddgr consults it to decide how to
    open a result, which is a program-execution path."""
    searcher, sandbox = make(tmp_path)
    searcher.search("pgxpool")
    env = sandbox.calls[0]["env"]
    assert not any(k for k in env if "TOKEN" in k or "KEY" in k or "SECRET" in k)
    assert "BROWSER" not in env
    assert "COORD_SERVER_URL" not in env, "the search client has no business knowing the board"


# --- results are data ------------------------------------------------------


def test_results_are_normalized(tmp_path):
    searcher, _ = make(tmp_path)
    results = searcher.search("pgxpool")
    assert results == [
        {
            "title": "Connection pooling in pgx",
            "url": "https://example.com/pgxpool",
            "abstract": "pgxpool manages a pool of connections.",
        }
    ]


def test_result_count_is_bounded_by_configuration(tmp_path):
    searcher, sandbox = make(tmp_path)
    searcher.search("pgxpool", count=500)
    argv = sandbox.calls[0]["argv"]
    assert argv[argv.index("-n") + 1] == "5"


def test_a_failing_client_raises_rather_than_reporting_no_results(tmp_path):
    searcher, _ = make(tmp_path, exit_code=2)
    with pytest.raises(WebSearchError):
        searcher.search("pgxpool")


def test_unparseable_output_raises(tmp_path):
    searcher, _ = make(tmp_path, stdout="<html>rate limited</html>")
    with pytest.raises(WebSearchError):
        searcher.search("pgxpool")


def test_empty_results_are_not_an_error(tmp_path):
    searcher, _ = make(tmp_path, stdout="[]")
    assert searcher.search("pgxpool") == []


# --- the backend must be able to confine it, or it is unavailable ----------


def test_a_backend_that_cannot_confine_the_policy_makes_it_unavailable(tmp_path):
    """Fail closed, and say so once at startup rather than on every search.

    This is the real macOS default: a Seatbelt profile matches IP literals, so a
    domain allow-list is unsatisfiable and the backend refuses to approximate
    one. The capability becomes unavailable — never unconfined.
    """
    from coord_monitor.sandbox.base import SandboxCapabilityError

    class RefusingSandbox(FakeSandbox):
        name = "refusing"

        def check_network(self, network):
            raise SandboxCapabilityError("can only allow loopback egress")

    config = Config(
        model_provider="a",
        model_id="b",
        scratch_dir=tmp_path / "s",
        web_search_client="ddgr",
    )
    searcher = WebSearch(config, RefusingSandbox(tmp_path / "s"))

    assert not searcher.enabled
    assert "cannot confine" in (searcher.unavailable or "")
    assert "UNAVAILABLE" in searcher.describe()

    with pytest.raises(WebSearchDisabled) as exc:
        searcher.search("pgxpool")
    # The message has to name the fix, or it is just a mystery with provenance.
    assert "COORD_MONITOR_SANDBOX_SRT_IMPL=srt" in str(exc.value)


def test_the_real_seatbelt_backend_refuses_a_web_policy(tmp_path):
    """The same thing, against the real backend rather than a stand-in."""
    from coord_monitor.sandbox.base import SandboxCapabilityError
    from coord_monitor.sandbox.srt import SeatbeltSandbox

    sandbox = SeatbeltSandbox(scratch_dir=tmp_path / "s")
    with pytest.raises(SandboxCapabilityError):
        sandbox.check_network(web_policy(SEARCH_CLIENTS["ddgr"].domains))
    # ...while the board policy, which is loopback here, stays satisfiable.
    sandbox.check_network(board_policy("http://localhost:8080"))


def test_docker_refuses_web_egress_without_a_constrained_network(tmp_path):
    """Every backend fails closed, including the one that could say yes.

    Docker's unit of policy is a network, not a host, so without a named network
    it would fall back to --network=bridge — unrestricted egress for a process
    acting on untrusted input. Naming a constrained network IS the bound, and it
    is the operator's deliberate act.
    """
    from coord_monitor.sandbox.base import SandboxCapabilityError
    from coord_monitor.sandbox.docker import DockerSandbox

    policy = web_policy(SEARCH_CLIENTS["ddgr"].domains)

    unbounded = DockerSandbox(scratch_dir=tmp_path / "s", image="img")
    with pytest.raises(SandboxCapabilityError):
        unbounded.check_network(policy)
    # The board policy is unaffected: that gap is one loopback service, and
    # narrowing it here would break board access on Linux for no gain.
    unbounded.check_network(board_policy("http://localhost:8080"))

    bounded = DockerSandbox(scratch_dir=tmp_path / "s", image="img", network_name="coord-web")
    bounded.check_network(policy)


def test_a_client_error_is_not_reported_as_an_empty_web(tmp_path):
    """ddgr exits 0 and prints `[]` when the request itself failed.

    Observed for real: with no egress, DNS fails, ddgr writes `[ERROR] <urlopen
    error ...>` to stderr and still exits 0 with an empty list. Reported as "no
    results", that becomes "the web has nothing on this" in a durable public
    reply.
    """
    config = Config(
        model_provider="a", model_id="b", scratch_dir=tmp_path / "s", web_search_client="ddgr"
    )

    class FailingClient(FakeSandbox):
        def run(self, argv, *, cwd=None, timeout=60.0, network=DENY, env=None):
            return RunResult(
                argv=tuple(argv),
                exit_code=0,
                stdout="[]\n",
                stderr="[ERROR] <urlopen error [Errno 8] nodename nor servname provided>\n",
                duration_s=0.0,
            )

    searcher = WebSearch(config, FailingClient(tmp_path / "s"))
    with pytest.raises(WebSearchError) as exc:
        searcher.search("pgxpool")
    assert "rather than an empty result set" in str(exc.value)


def test_a_genuinely_empty_result_set_is_still_empty(tmp_path):
    """The counterpart: silence on stderr means the search really found nothing."""
    searcher, _ = make(tmp_path, stdout="[]")
    assert searcher.search("a query with no hits") == []
