"""The loop is N one-shot cycles, and owes its supervisor three things.

ADR 0025 D4 (amended 2026-08-12) makes ``run --every`` the supported way to keep
an assistant running, on the strength of I-5: a cycle is stateless, so repeating
it in-process is indistinguishable from repeating it from cron. These tests hold
that claim up — the loop must stop promptly on a signal, must not stampede a
shared board, and must back off when cycles fail — and the last test is the one
that keeps the loop from quietly becoming the daemon D4 still rejects.
"""

from __future__ import annotations

import threading

import pytest

from coord_monitor import run as run_module
from coord_monitor.config import Config
from coord_monitor.run import LoopPolicy, parse_duration


@pytest.fixture
def config(tmp_path):
    return Config(
        model_provider="anthropic",
        model_id="m",
        scratch_dir=tmp_path / "scratch",
    )


# -- durations --------------------------------------------------------------


@pytest.mark.parametrize(
    ("text", "seconds"),
    [
        ("300", 300.0),  # bare numbers stay seconds: --interval 300 is unchanged
        ("30s", 30.0),
        ("5m", 300.0),
        ("1h", 3600.0),
        ("1.5m", 90.0),
        (" 5 min ", 300.0),
        ("2H", 7200.0),
    ],
)
def test_parse_duration(text, seconds):
    assert parse_duration(text) == seconds


@pytest.mark.parametrize("text", ["", "soon", "5 fortnights", "-5m", "0", "5m30s"])
def test_parse_duration_rejects_nonsense(text):
    with pytest.raises(ValueError):
        parse_duration(text)


# -- spacing ----------------------------------------------------------------


def test_no_failures_means_one_interval_plus_jitter():
    policy = LoopPolicy(interval_s=300.0, jitter=0.1)
    assert policy.delay_after(0, rand=lambda: 0.0) == 300.0
    assert policy.delay_after(0, rand=lambda: 1.0) == pytest.approx(330.0)


def test_jitter_is_one_sided_so_the_interval_is_a_floor():
    """Never fire *early*: a shorter interval than asked for is a surprise."""
    policy = LoopPolicy(interval_s=60.0, jitter=0.5)
    for r in (0.0, 0.25, 0.5, 0.99, 1.0):
        assert policy.delay_after(0, rand=lambda value=r: value) >= 60.0


def test_failures_back_off_exponentially_up_to_the_cap():
    policy = LoopPolicy(interval_s=60.0, jitter=0.0, max_backoff_s=600.0)
    delays = [policy.delay_after(n, rand=lambda: 0.0) for n in range(6)]
    assert delays == [60.0, 120.0, 240.0, 480.0, 600.0, 600.0]


def test_backoff_cap_never_shortens_a_long_interval():
    """An operator asking for 2h cycles gets 2h, cap or no cap."""
    policy = LoopPolicy(interval_s=7200.0, jitter=0.0, max_backoff_s=600.0)
    assert policy.delay_after(0, rand=lambda: 0.0) == 7200.0


# -- the loop ---------------------------------------------------------------


class RecordingCycle:
    """Stands in for run_cycle, returning a scripted sequence of exit codes."""

    def __init__(self, codes):
        self.codes = list(codes)
        self.calls = 0

    def __call__(self, config, *, skip_if_idle=True, **_kw):
        self.calls += 1
        return self.codes.pop(0) if self.codes else 0


def test_max_cycles_stops_without_a_trailing_sleep(config):
    cycle = RecordingCycle([0, 0])
    slept: list[float] = []
    stop = _RecordingEvent(slept)

    policy = LoopPolicy(60.0, max_cycles=2)
    assert run_module.run_loop(config, policy, stop=stop, cycle=cycle) == 0
    assert cycle.calls == 2
    assert slept == [pytest.approx(60.0, rel=0.2)], "must not sleep after the final cycle"


def test_a_signal_during_a_cycle_stops_the_loop_after_it(config):
    """SIGTERM mid-cycle: finish that cycle, then exit. Do not start another."""
    stop = threading.Event()

    def cycle(config, *, skip_if_idle=True, **_kw):
        stop.set()  # as if a supervisor had signalled us mid-cycle
        return 0

    recorder = RecordingCycle([])

    def counting(config, **kw):
        recorder.calls += 1
        return cycle(config, **kw)

    assert run_module.run_loop(config, LoopPolicy(3600.0), stop=stop, cycle=counting) == 0
    assert recorder.calls == 1, "no second cycle after the stop event"


def test_a_pre_set_stop_event_runs_nothing(config):
    stop = threading.Event()
    stop.set()
    cycle = RecordingCycle([0])
    assert run_module.run_loop(config, LoopPolicy(60.0), stop=stop, cycle=cycle) == 0
    assert cycle.calls == 0


def test_failures_do_not_end_the_loop_and_a_success_resets_backoff(config):
    """A board that comes back is picked up at the interval, not the backoff."""
    slept: list[float] = []
    cycle = RecordingCycle([1, 1, 0, 0])
    stop = _RecordingEvent(slept)

    run_module.run_loop(
        config,
        LoopPolicy(60.0, jitter=0.0, max_cycles=4),
        stop=stop,
        cycle=cycle,
        rand=lambda: 0.0,
    )

    assert cycle.calls == 4
    assert slept == [120.0, 240.0, 60.0], "back off, back off further, then reset to interval"


def test_the_loop_keeps_no_state_between_cycles(config, monkeypatch):
    """The whole basis of the amendment: every cycle rebuilds from configuration.

    If this ever fails, `--every` has become the daemon ADR 0025 alternative 5
    rejects, and the amendment's reasoning no longer holds.
    """
    builds: list[object] = []

    class Assembly:
        def __init__(self):
            self.sandbox = type("S", (), {"describe": lambda self: "stub"})()
            self.tool_names = ()

        def agent(self, prompt):
            return "ok"

    def build_agent(config):
        assembly = Assembly()
        builds.append(assembly)
        return assembly

    monkeypatch.setattr(run_module, "peek_board", lambda config, board=None: run_module.Peek(1, 1))
    monkeypatch.setattr("coord_monitor.agent.build_agent", build_agent)

    stop = _RecordingEvent([])
    run_module.run_loop(config, LoopPolicy(60.0, max_cycles=3), stop=stop, rand=lambda: 0.0)

    assert len(builds) == 3
    assert len({id(b) for b in builds}) == 3, "each cycle must build its own agent"


def test_an_assembly_failure_is_a_failed_cycle_not_a_dead_loop(config, monkeypatch):
    """A missing provider extra must back off, not take the process down."""
    monkeypatch.setattr(run_module, "peek_board", lambda config, board=None: run_module.Peek(1, 1))
    monkeypatch.setattr(
        "coord_monitor.agent.build_agent",
        lambda config: (_ for _ in ()).throw(ImportError("no anthropic extra installed")),
    )
    assert run_module.run_cycle(config) == 1


def test_a_configuration_error_is_fatal(config, monkeypatch):
    """Nothing about waiting fixes a missing model id, so do not retry it."""
    from coord_monitor.config import ConfigError

    monkeypatch.setattr(run_module, "peek_board", lambda config, board=None: run_module.Peek(1, 1))
    monkeypatch.setattr(
        "coord_monitor.agent.build_agent",
        lambda config: (_ for _ in ()).throw(ConfigError("COORD_MONITOR_MODEL_ID is required")),
    )
    with pytest.raises(ConfigError):
        run_module.run_cycle(config)


class _RecordingEvent(threading.Event):
    """An Event whose wait() records the delay and returns immediately."""

    def __init__(self, sink):
        super().__init__()
        self.sink = sink

    def wait(self, timeout=None):
        if timeout is not None:
            self.sink.append(timeout)
        return self.is_set()


# -- the flags --------------------------------------------------------------


def test_every_accepts_durations_and_loop_still_works():
    parser = run_module.build_parser()
    assert parser.parse_args(["run", "--every", "5m"]).every == "5m"
    args = parser.parse_args(["run", "--loop", "--interval", "30"])
    assert args.loop is True and args.interval == 30.0
    assert parser.parse_args(["run"]).every is None
