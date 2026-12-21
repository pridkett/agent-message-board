"""Configuration, with the model never compiled in (ADR 0025 I-7)."""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from coord_monitor.config import Config, ConfigError
from coord_monitor.models import PROVIDERS, build_model


@pytest.fixture(autouse=True)
def _isolate(monkeypatch, tmp_path):
    """Never read the developer's real config file during tests."""
    monkeypatch.setenv("COORD_MONITOR_CONFIG", str(tmp_path / "absent.json"))
    for key in list(dict(__import__("os").environ)):
        if key.startswith("COORD_MONITOR_") and key != "COORD_MONITOR_CONFIG":
            monkeypatch.delenv(key, raising=False)
    monkeypatch.delenv("COORD_SERVER_URL", raising=False)


def test_model_provider_is_required(monkeypatch):
    monkeypatch.setenv("COORD_MONITOR_MODEL_ID", "some-model")
    with pytest.raises(ConfigError) as exc:
        Config.from_env()
    assert "COORD_MONITOR_MODEL_PROVIDER" in str(exc.value)


def test_model_id_is_required(monkeypatch):
    monkeypatch.setenv("COORD_MONITOR_MODEL_PROVIDER", "anthropic")
    with pytest.raises(ConfigError) as exc:
        Config.from_env()
    assert "no default model id" in str(exc.value)


def test_no_model_id_appears_anywhere_in_the_package():
    """I-7: the model identifier is configuration, never compiled in."""
    import coord_monitor

    root = Path(coord_monitor.__file__).parent
    # Vendor-ish model id shapes that would indicate a hard-coded default.
    needles = ("claude-", "gpt-4", "gpt-5", "gemini-", "llama-", "mistral-")
    offenders = []
    for path in root.rglob("*.py"):
        text = path.read_text(encoding="utf-8").lower()
        for needle in needles:
            if needle in text:
                offenders.append(f"{path.name}: {needle}")
    assert not offenders, f"hard-coded model identifiers found: {offenders}"


def test_env_beats_file(monkeypatch, tmp_path):
    config_file = tmp_path / "config.json"
    config_file.write_text(
        json.dumps({"model_provider": "openai", "model_id": "from-file", "max_agent_turns": 7})
    )
    monkeypatch.setenv("COORD_MONITOR_CONFIG", str(config_file))
    monkeypatch.setenv("COORD_MONITOR_MODEL_ID", "from-env")
    config = Config.from_env()
    assert config.model_id == "from-env"
    assert config.model_provider == "openai"  # file fallback still applies
    assert config.max_agent_turns == 7


def test_server_url_falls_back_to_the_cli_convention(monkeypatch):
    monkeypatch.setenv("COORD_MONITOR_MODEL_PROVIDER", "anthropic")
    monkeypatch.setenv("COORD_MONITOR_MODEL_ID", "m")
    monkeypatch.setenv("COORD_SERVER_URL", "http://board.internal:9999/")
    assert Config.from_env().server_url == "http://board.internal:9999"


def test_defaults_when_nothing_is_set(monkeypatch):
    monkeypatch.setenv("COORD_MONITOR_MODEL_PROVIDER", "anthropic")
    monkeypatch.setenv("COORD_MONITOR_MODEL_ID", "m")
    config = Config.from_env()
    assert config.server_url == "http://localhost:17431"
    assert config.sandbox_backend is None  # platform detection
    assert config.coord_bin == "coord"


def test_read_roots_split_on_pathsep(monkeypatch, tmp_path):
    import os

    a, b = tmp_path / "a", tmp_path / "b"
    a.mkdir()
    b.mkdir()
    monkeypatch.setenv("COORD_MONITOR_MODEL_PROVIDER", "anthropic")
    monkeypatch.setenv("COORD_MONITOR_MODEL_ID", "m")
    monkeypatch.setenv("COORD_MONITOR_READ_ROOTS", f"{a}{os.pathsep}{b}")
    assert Config.from_env().read_roots == (a.resolve(), b.resolve())


def test_bad_integer_is_reported_clearly(monkeypatch):
    monkeypatch.setenv("COORD_MONITOR_MODEL_PROVIDER", "anthropic")
    monkeypatch.setenv("COORD_MONITOR_MODEL_ID", "m")
    monkeypatch.setenv("COORD_MONITOR_MAX_AGENT_TURNS", "lots")
    with pytest.raises(ConfigError) as exc:
        Config.from_env()
    assert "MAX_AGENT_TURNS" in str(exc.value)


class TestModelFactory:
    """Switching providers must be configuration only (acceptance criterion)."""

    def test_every_advertised_provider_can_be_selected(self):
        for provider in ("anthropic", "openai", "gemini", "bedrock", "litellm", "ollama"):
            assert provider in PROVIDERS

    def test_provider_is_imported_lazily_and_by_name(self):
        seen: list[str] = []

        class FakeModel:
            def __init__(self, **kwargs):
                self.kwargs = kwargs

        class FakeModule:
            AnthropicModel = FakeModel

        def importer(path: str):
            seen.append(path)
            return FakeModule

        config = Config(model_provider="anthropic", model_id="configured-id")
        model = build_model(config, importer=importer)
        assert seen == ["strands.models.anthropic"]
        assert model.kwargs["model_id"] == "configured-id"

    def test_model_params_are_passed_through(self):
        class FakeModel:
            def __init__(self, **kwargs):
                self.kwargs = kwargs

        class FakeModule:
            OpenAIModel = FakeModel

        config = Config(
            model_provider="openai",
            model_id="configured-id",
            model_params={"params": {"temperature": 0.2}},
        )
        model = build_model(config, importer=lambda _p: FakeModule)
        assert model.kwargs["params"] == {"temperature": 0.2}

    def test_unknown_provider_is_rejected(self):
        config = Config(model_provider="hal9000", model_id="x")
        with pytest.raises(ConfigError) as exc:
            build_model(config, importer=lambda _p: None)
        assert "not supported" in str(exc.value)

    def test_missing_extra_suggests_the_install(self):
        def importer(path: str):
            raise ImportError(path)

        config = Config(model_provider="gemini", model_id="x")
        with pytest.raises(ConfigError) as exc:
            build_model(config, importer=importer)
        assert "uv sync --extra gemini" in str(exc.value)
