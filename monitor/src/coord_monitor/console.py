"""Terminal output: pleasant at a TTY, inert everywhere else.

A monitor is read in two very different places. In a terminal it is something
you leave running in the corner of a screen, so it should be legible at a
glance -- which cycle, how long, what it decided. Under launchd or systemd the
same stream is a log file grepped a year later, where every escape byte is
noise that breaks `grep`, `awk`, and anyone's terminal on `cat`.

So there are two modes and the plain one is the default. Plain keeps the
original log format byte-for-byte, because scheduled runs already write it and
changing it would break existing greps. Rich rendering applies only when
something is definitely watching.

Detection is conservative and ordered: an explicit ``--color`` choice, then
NO_COLOR (https://no-color.org), then FORCE_COLOR, then TERM=dumb, then
isatty(). Anything ambiguous resolves to plain.

`rich` is a direct dependency (pyproject, pinned). Nothing here is on the board
path: this module renders, and every function in it is safe to no-op.
"""

from __future__ import annotations

import logging
import os
import sys
from collections.abc import Mapping
from typing import IO

from rich.box import ROUNDED
from rich.console import Console
from rich.logging import RichHandler
from rich.panel import Panel
from rich.table import Table
from rich.text import Text
from rich.theme import Theme

# One vocabulary for the whole program, so "quiet" looks the same everywhere it
# appears rather than each call site inventing a colour.
THEME = Theme(
    {
        "logging.level.debug": "dim",
        "logging.level.info": "cyan",
        "logging.level.warning": "yellow",
        "logging.level.error": "bold red",
        "logging.level.critical": "bold white on red",
        "monitor.key": "dim",
        "monitor.value": "default",
        "monitor.quiet": "dim",
        "monitor.busy": "magenta",
        "monitor.good": "green",
        "monitor.title": "bold cyan",
        "monitor.summary": "italic",
    }
)

PLAIN_FORMAT = "%(asctime)s %(levelname)-7s %(name)s %(message)s"

# Chatty at INFO, and none of it is about the board.
NOISY_LOGGERS = ("httpx", "httpcore", "urllib3", "botocore", "boto3", "anthropic", "openai")

_console: Console | None = None


def color_enabled(
    stream: IO[str] | None = None,
    *,
    mode: str = "auto",
    env: Mapping[str, str] | None = None,
) -> bool:
    """Should this stream get rich rendering?"""
    env = os.environ if env is None else env
    if mode == "always":
        return True
    if mode == "never":
        return False

    # NO_COLOR outranks FORCE_COLOR: someone suppressing colour is more likely
    # piping into something fragile than someone requesting it is being denied.
    if env.get("NO_COLOR"):
        return False
    if env.get("FORCE_COLOR"):
        return True
    if env.get("TERM", "").lower() in ("dumb", ""):
        return False

    stream = stream if stream is not None else sys.stderr
    try:
        return bool(stream.isatty())
    except (AttributeError, ValueError):  # closed or exotic stream
        return False


def get_console(stream: IO[str] | None = None, *, color: bool = True) -> Console:
    """The one Console. Writes to stderr so stdout stays pipeable."""
    global _console
    if _console is None:
        _console = Console(
            file=stream or sys.stderr,
            theme=THEME,
            # A supervisor's captured stream is not a terminal, and rich would
            # otherwise strip the layout along with the colour. Forcing it on
            # only when we have decided colour is wanted keeps both honest.
            force_terminal=color or None,
            no_color=not color,
            soft_wrap=False,
        )
    return _console


def reset_console() -> None:
    """Drop the cached Console. For tests, which vary the environment."""
    global _console
    _console = None


def configure_logging(
    verbose: bool = False,
    *,
    mode: str = "auto",
    stream: IO[str] | None = None,
) -> bool:
    """Install the right handler for wherever this output is going.

    Returns whether rich rendering is on, so callers can match their own output.
    """
    stream = stream if stream is not None else sys.stderr
    color = color_enabled(stream, mode=mode)
    reset_console()

    handler: logging.Handler
    if color:
        handler = RichHandler(
            console=get_console(stream, color=True),
            show_path=False,
            rich_tracebacks=True,
            markup=False,  # log messages are data; never let them inject markup
            log_time_format="%H:%M:%S",
        )
    else:
        handler = logging.StreamHandler(stream)
        handler.setFormatter(logging.Formatter(PLAIN_FORMAT))

    root = logging.getLogger()
    for existing in list(root.handlers):
        root.removeHandler(existing)
    root.addHandler(handler)
    root.setLevel(logging.DEBUG if verbose else logging.INFO)

    for noisy in NOISY_LOGGERS:
        logging.getLogger(noisy).setLevel(logging.WARNING)
    return color


def format_duration(seconds: float) -> str:
    """``95`` -> ``1m35s``. Durations are read, not calculated."""
    seconds = max(0.0, float(seconds))
    if seconds < 1:
        return f"{seconds * 1000:.0f}ms"
    if seconds < 60:
        return f"{seconds:.1f}s".replace(".0s", "s")
    minutes, rest = divmod(int(round(seconds)), 60)
    if minutes < 60:
        return f"{minutes}m{rest:02d}s" if rest else f"{minutes}m"
    hours, minutes = divmod(minutes, 60)
    return f"{hours}h{minutes:02d}m" if minutes else f"{hours}h"


def print_banner(title: str, fields: Mapping[str, object], *, color: bool = True) -> None:
    """A titled block of aligned key/value pairs.

    Plain mode gets the identical facts as one ``key=value`` line, so a log file
    loses the drawing and nothing else.
    """
    items = [(str(k), str(v)) for k, v in fields.items() if v not in (None, "")]
    if not color:
        print(f"{title}: " + " ".join(f"{k}={v}" for k, v in items), file=sys.stderr)
        return

    grid = Table.grid(padding=(0, 2))
    grid.add_column(justify="right", style="monitor.key")
    grid.add_column(style="monitor.value")
    for key, value in items:
        grid.add_row(key, value)
    get_console(color=True).print(
        Panel(
            grid,
            title=Text(title, style="monitor.title"),
            title_align="left",
            box=ROUNDED,
            expand=False,
        )
    )


def print_summary(title: str, body: str, *, color: bool = True) -> None:
    """The model's own words, set apart from the machinery around them.

    Board-derived text, so it is rendered as literal Text: no markup parsing,
    no highlighting rules that could be steered by what an agent wrote.
    """
    body = body.strip()
    if not color:
        print(f"--- {title} ---\n{body}")
        return
    get_console(color=True).print(
        Panel(
            Text(body, style="monitor.summary"),
            title=Text(title, style="monitor.good"),
            title_align="left",
            box=ROUNDED,
            padding=(0, 1),
        )
    )


def log_status(
    logger: logging.Logger, message: str, *, tone: str = "quiet", color: bool = True
) -> None:
    """A one-line status, dimmed so it reads as background rather than event."""
    if color:
        logger.info("%s", Text(message, style=f"monitor.{tone}"))
    else:
        logger.info("%s", message)
