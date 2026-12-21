"""The argv allow-list — defense in depth ahead of the kernel (ADR 0025 D3).

Neither sandbox backend is perfect, and both are harder to audit than a list.
This module is the list: the assistant's real capability set at the process
level, reviewable at a glance, enforced *before* anything reaches a backend.

Two rules that keep this honest:

1. Only argv[0] basenames in ``ALLOWED_COMMANDS`` may run.
2. Shell metacharacters never reach a shell. Commands are executed as an argv
   vector, never through ``sh -c``, so ``rg foo; curl evil.com`` is one
   command named ``rg`` with silly arguments, not two commands.
"""

from __future__ import annotations

import os
import shlex
from collections.abc import Sequence

from .sandbox.base import CommandNotAllowedError

ALLOWED_COMMANDS: dict[str, str] = {
    # The board. ADR 0025 D2: this is the *only* way the assistant reaches it.
    "coord": "The board's normative CLI client (ADR 0010).",
    # Reading source the assistant is asked about. Read-only subcommands are
    # enforced separately, below.
    "git": "Read-only inspection of local repositories (log, show, diff, grep, ls-files).",
    "rg": "ripgrep: content search across read-only repository mounts.",
    # Web research (ADR 0025 D3), and the only command besides `coord` that is
    # ever granted egress. Its flags are bounded below: several of ddgr's would
    # turn a search client into something else entirely.
    "ddgr": "DuckDuckGo search client; the one web-research capability.",
    # A small read-only utility set. Deliberately small; growing it is a
    # reviewable diff rather than an emergent capability.
    "cat": "Print a file the assistant has already located.",
    "head": "First lines of a file.",
    "tail": "Last lines of a file.",
    "ls": "Directory listing.",
    "find": "Filename search.",
    "wc": "Count lines/words/bytes.",
    "file": "Identify a file's type.",
    "sort": "Sort lines of text.",
    "uniq": "Deduplicate adjacent lines.",
    "jq": "Filter JSON — chiefly `coord --json` output.",
    "sed": "Stream edit (used for extraction; writes go nowhere but stdout).",
    "awk": "Field extraction from text output.",
    "date": "Current time, for relative-age judgements.",
    "echo": "Emit a literal string.",
}
"""Command basename -> why it exists. Adding an entry is adding a capability."""

# ADR 0024 D3: the assistant has no write access to any source repository.
# `git` is in the list to *read* repositories, so its subcommands are bounded
# too. This is a whitelist because git's write surface is far larger than its
# read surface.
ALLOWED_GIT_SUBCOMMANDS: frozenset[str] = frozenset(
    {
        "log",
        "show",
        "diff",
        "grep",
        "blame",
        "status",
        "ls-files",
        "ls-tree",
        "rev-parse",
        "shortlog",
        "describe",
        "cat-file",
        "for-each-ref",
        "branch",
        "tag",
        "remote",
        "config",  # reads only; `--get`/`--list` are the intent, writes are refused below
    }
)

_GIT_CONFIG_WRITE_FLAGS = frozenset(
    {"--add", "--unset", "--unset-all", "--replace-all", "--edit", "-e", "--rename-section"}
)

# ddgr is a search client, but several of its flags make it something else, and
# they are the flags an injected instruction would reach for. An ALLOW-list,
# not a deny-list, so a future ddgr release cannot add a dangerous flag that
# this file has never heard of:
#
#   --url-handler UTIL   runs `Popen([UTIL, url])` — arbitrary program execution
#   -j / --ducky         opens the first result in a browser, via the same path
#   --gb / --gui-browser same
#   -p / --proxy         tunnels every query through an attacker-named host,
#                        which is exfiltration with the sandbox's blessing
#   --unsafe             disables safe search
#
# What remains is querying and formatting, which is all a search client needs.
ALLOWED_DDGR_FLAGS: frozenset[str] = frozenset(
    {
        "--json",
        "--np",
        "--noprompt",
        "-n",
        "--num",
        "-w",
        "--site",
        "-t",
        "--time",
        "-x",
        "--expand",
        "-r",
        "--reg",
        "-C",
        "--nocolor",
        "--colorize",
        "--noua",
        "--rev",
        "--reverse",
    }
)


def _basename(command: str) -> str:
    return os.path.basename(command)


def check_argv(argv: Sequence[str]) -> tuple[str, ...]:
    """Validate ``argv`` against the allow-list, returning it as a tuple.

    Raises ``CommandNotAllowedError`` with an explanation naming the offending
    element. The message is safe to hand back to the model: it says what was
    refused, not how to get around it.
    """
    argv = tuple(argv)
    if not argv:
        raise CommandNotAllowedError("Refused: empty command.")

    for element in argv:
        if not isinstance(element, str):
            raise CommandNotAllowedError(f"Refused: argv element is not a string: {element!r}")
        if "\x00" in element:
            raise CommandNotAllowedError("Refused: argv element contains a NUL byte.")

    name = _basename(argv[0])
    if name not in ALLOWED_COMMANDS:
        allowed = ", ".join(sorted(ALLOWED_COMMANDS))
        raise CommandNotAllowedError(
            f"Refused: {name!r} is not in the monitor's argv allow-list. "
            f"Allowed commands: {allowed}."
        )

    if name == "git":
        _check_git(argv)
    if name == "ddgr":
        _check_ddgr(argv)
    return argv


def check_coord_arguments(args: Sequence[str]) -> None:
    """Reject connection overrides in untrusted args, before adding trusted flags.

    This is separate from check_argv: the fully constructed Board argv contains
    legitimate operator-owned connection flags and may be rechecked by a backend.
    """
    for arg in args:
        flag = arg.split("=", 1)[0]
        if flag in {"--server", "--profile", "--config", "--token"}:
            raise CommandNotAllowedError(
                f"Refused: `coord {flag}` overrides the operator's board identity or route. "
                "Use the configured board capabilities; connection options are operator-only."
            )


def _check_ddgr(argv: Sequence[str]) -> None:
    """Bound the search client to searching (see ALLOWED_DDGR_FLAGS)."""
    for element in argv[1:]:
        if not element.startswith("-"):
            continue  # a query term
        flag = element.split("=", 1)[0]
        if flag in ALLOWED_DDGR_FLAGS:
            continue
        raise CommandNotAllowedError(
            f"Refused: `ddgr {flag}` is not one of the search flags the monitor allows. "
            "Several ddgr flags turn it into something other than a search client — "
            "--url-handler and --ducky execute a program, --proxy redirects every query "
            "through a named host. Allowed: " + ", ".join(sorted(ALLOWED_DDGR_FLAGS)) + "."
        )


# Global git options that consume the NEXT argv element. Without knowing these,
# the subcommand cannot be located: in `git -C /repo log`, the first positional
# is `/repo`, so the check would refuse a legitimate read as `git /repo`.
_GIT_GLOBAL_VALUE_FLAGS: frozenset[str] = frozenset(
    {"-C", "--git-dir", "--work-tree", "--namespace"}
)

# Global git options allowed to appear before the subcommand. An allow-list,
# because two of the ones NOT here are execution primitives:
#
#   -c <name>=<value>   sets config for this invocation, and `-c alias.x='!sh …'`
#                       makes `git x` run a shell command. Reading a repository
#                       never needs it.
#   --exec-path=<path>  relocates the directory git runs its helper binaries
#                       from, which is arbitrary execution with a git wrapper.
#
# `git config` writes are refused separately below; this is about the flags that
# precede the subcommand.
_GIT_GLOBAL_ALLOWED_FLAGS: frozenset[str] = frozenset(
    {
        "-C",
        "--git-dir",
        "--work-tree",
        "--namespace",
        "--no-pager",
        "-P",
        "--literal-pathspecs",
        "--no-replace-objects",
        "--bare",
        "--version",
        "--help",
    }
)


def _git_subcommand(argv: Sequence[str]) -> str | None:
    """Return the subcommand, skipping global flags and their values."""
    index = 1
    while index < len(argv):
        item = argv[index]
        if not item.startswith("-"):
            return item
        name = item.split("=", 1)[0]
        if name not in _GIT_GLOBAL_ALLOWED_FLAGS:
            raise CommandNotAllowedError(
                f"Refused: `git {name}` is not an allowed global git option. "
                "`-c` can define an alias that runs a shell command and `--exec-path` "
                "relocates the binaries git executes, so global options are allow-listed: "
                + ", ".join(sorted(_GIT_GLOBAL_ALLOWED_FLAGS))
                + "."
            )
        # `-C /repo` consumes its value; `--git-dir=/repo` carries it inline.
        if name in _GIT_GLOBAL_VALUE_FLAGS and "=" not in item:
            index += 1
        index += 1
    return None


def _check_git(argv: Sequence[str]) -> None:
    subcommand = _git_subcommand(argv)
    if subcommand is None:
        # Bare `git` / `git --version`: harmless.
        return
    if subcommand not in ALLOWED_GIT_SUBCOMMANDS:
        raise CommandNotAllowedError(
            f"Refused: `git {subcommand}` is not a read-only git subcommand. "
            "The monitor holds no write access to any source repository "
            "(ADR 0024 D3). Allowed: " + ", ".join(sorted(ALLOWED_GIT_SUBCOMMANDS)) + "."
        )
    if subcommand == "config":
        for flag in argv[1:]:
            if flag in _GIT_CONFIG_WRITE_FLAGS:
                raise CommandNotAllowedError(
                    f"Refused: `git config {flag}` writes configuration; only reads are allowed."
                )
        # `git config section.key value` (two positionals after `config`) is a write.
        positionals = [a for a in argv[argv.index("config") + 1 :] if not a.startswith("-")]
        if len(positionals) >= 2:
            raise CommandNotAllowedError(
                "Refused: `git config <key> <value>` writes configuration; only reads are allowed."
            )


def check_command_string(command: str) -> tuple[str, ...]:
    """Parse a shell-ish string into an argv and check it.

    The framework's shell tool hands us a string. We refuse anything that would
    have *needed* a shell to mean what it says — pipelines, redirection,
    substitution, chaining — rather than running it through one. Board content
    is untrusted (ADR 0024 D3), and a shell is the wrong thing to point at it.
    """
    forbidden = {
        "|": "pipelines",
        "&": "backgrounding or chaining",
        ";": "command chaining",
        ">": "output redirection",
        "<": "input redirection",
        "`": "command substitution",
        "$(": "command substitution",
        "\n": "multiple lines",
    }
    for token, why in forbidden.items():
        if token in command:
            raise CommandNotAllowedError(
                f"Refused: {why} ({token!r}) is not available. The monitor runs one "
                "allow-listed command at a time as an argv vector, never through a shell. "
                "Run the steps as separate commands."
            )
    try:
        argv = shlex.split(command)
    except ValueError as exc:  # unbalanced quotes
        raise CommandNotAllowedError(f"Refused: could not parse command: {exc}") from exc
    checked = check_argv(argv)
    if _basename(checked[0]) == "coord":
        check_coord_arguments(checked[1:])
    return checked
