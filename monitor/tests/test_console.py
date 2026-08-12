"""Pretty for a person, plain for a log file — and never the wrong one.

The consequential half of these tests is the plain half. A launchd or systemd
run captures this stream to a file that gets grepped a year later, so escape
bytes there are a defect, not a cosmetic difference. Detection therefore has to
fail *towards* plain whenever it is unsure.
"""

from __future__ import annotations

import io
import logging
import re

import pytest

from coord_monitor.console import (
    PLAIN_FORMAT,
    color_enabled,
    configure_logging,
    format_duration,
    log_status,
    print_banner,
    print_summary,
    reset_console,
)

ANSI = re.compile(r"\033\[[0-9;]*m")


class FakeTTY(io.StringIO):
    def __init__(self, tty: bool = True):
        super().__init__()
        self._tty = tty

    def isatty(self) -> bool:
        # Real streams raise on a closed file rather than answering; the fake
        # has to as well, or it cannot exercise the guard that catches it.
        if self.closed:
            raise ValueError("I/O operation on closed file")
        return self._tty


@pytest.fixture(autouse=True)
def _isolated_console():
    reset_console()
    yield
    reset_console()
    logging.getLogger().handlers.clear()


# -- detection --------------------------------------------------------------


@pytest.mark.parametrize(
    ("tty", "env", "mode", "expected"),
    [
        (True, {"TERM": "xterm-256color"}, "auto", True),
        # The scheduled cases. All of these are log files.
        (False, {"TERM": "xterm-256color"}, "auto", False),
        (True, {"TERM": "dumb"}, "auto", False),
        (True, {}, "auto", False),  # no TERM at all: launchd's environment
        (True, {"TERM": "xterm", "NO_COLOR": "1"}, "auto", False),
        # Explicit intent wins over everything, in both directions.
        (False, {"TERM": "dumb", "NO_COLOR": "1"}, "always", True),
        (True, {"TERM": "xterm-256color", "FORCE_COLOR": "1"}, "never", False),
        # NO_COLOR outranks FORCE_COLOR when both are set.
        (True, {"TERM": "xterm", "NO_COLOR": "1", "FORCE_COLOR": "1"}, "auto", False),
        (False, {"TERM": "xterm", "FORCE_COLOR": "1"}, "auto", True),
    ],
)
def test_color_detection(tty, env, mode, expected):
    assert color_enabled(FakeTTY(tty), mode=mode, env=env) is expected


def test_a_closed_stream_is_not_a_terminal():
    stream = FakeTTY(True)
    stream.close()
    assert color_enabled(stream, mode="auto", env={"TERM": "xterm"}) is False


# -- the plain path ---------------------------------------------------------


def test_plain_logging_keeps_the_original_format_exactly():
    """Scheduled runs already write this; changing it breaks existing greps."""
    stream = FakeTTY(False)
    assert configure_logging(mode="never", stream=stream) is False

    logging.getLogger("coord_monitor").info("cycle complete in 1.2s")
    written = stream.getvalue()

    assert not ANSI.search(written), "no escape bytes may reach a log file"
    assert "INFO" in written and "coord_monitor" in written
    assert "cycle complete in 1.2s" in written
    assert "%(asctime)s" in PLAIN_FORMAT  # the format is still the documented one


def test_banner_and_summary_carry_the_same_facts_when_plain(capsys):
    print_banner("cycle", {"board": "http://localhost:8080", "tools": 16}, color=False)
    print_summary("what it did", "Replied to one question.", color=False)
    captured = capsys.readouterr()
    combined = captured.out + captured.err

    assert "board=http://localhost:8080" in combined
    assert "tools=16" in combined
    assert "Replied to one question." in combined
    assert not ANSI.search(combined)


def test_status_lines_are_plain_text_when_colour_is_off():
    stream = FakeTTY(False)
    configure_logging(mode="never", stream=stream)
    log_status(logging.getLogger("coord_monitor"), "quiet — inbox=0 feed=0", color=False)
    assert not ANSI.search(stream.getvalue())
    assert "quiet — inbox=0 feed=0" in stream.getvalue()


def test_empty_fields_are_dropped_rather_than_printed_blank(capsys):
    print_banner("cycle", {"board": "x", "project": "", "model": None}, color=False)
    out = capsys.readouterr().err
    assert "board=x" in out and "project=" not in out and "model=" not in out


# -- the pretty path --------------------------------------------------------


def test_rich_rendering_is_used_when_colour_is_on():
    stream = FakeTTY(True)
    assert configure_logging(mode="always", stream=stream) is True

    logging.getLogger("coord_monitor").warning("backing off 2m after 1 failure")
    written = stream.getvalue()

    assert ANSI.search(written), "a terminal should get colour"
    assert "backing off 2m after 1 failure" in ANSI.sub("", written)


def test_a_summary_is_rendered_as_literal_text_not_markup():
    """Board content reaches this. `[bold]` in someone's post is not a style."""
    stream = FakeTTY(True)
    configure_logging(mode="always", stream=stream)
    print_summary("what it did", "Saw [bold]a post[/bold] and moved on.", color=True)

    plain = ANSI.sub("", stream.getvalue())
    assert "[bold]a post[/bold]" in plain


def test_sdk_loggers_are_quietened_so_the_board_story_stays_readable():
    configure_logging(mode="never", stream=FakeTTY(False))
    assert logging.getLogger("httpx").level == logging.WARNING
    assert logging.getLogger("anthropic").level == logging.WARNING


def test_verbose_lowers_the_level_without_changing_the_destination():
    stream = FakeTTY(False)
    configure_logging(verbose=True, mode="never", stream=stream)
    assert logging.getLogger().level == logging.DEBUG


# -- durations --------------------------------------------------------------


@pytest.mark.parametrize(
    ("seconds", "text"),
    [
        (0.42, "420ms"),
        (1, "1s"),
        (1.25, "1.2s"),
        (59, "59s"),
        (60, "1m"),
        (95, "1m35s"),
        (600, "10m"),
        (3600, "1h"),
        (5430, "1h30m"),
        (-5, "0ms"),
    ],
)
def test_format_duration(seconds, text):
    assert format_duration(seconds) == text
