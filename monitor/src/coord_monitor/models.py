"""Model construction from configuration (ADR 0025 I-7, D6).

The provider and the model id are configuration and are never compiled in.
This module is the other half of D6's shim: providers are imported lazily by
name, so swapping vendors is an environment variable, and a provider whose
constructor moves upstream is a one-line change here.

No provider is imported at module import time. That matters for I-6 as much as
for I-7: a machine with only the Anthropic extra installed must not fail
because this file mentions OpenAI.
"""

from __future__ import annotations

from collections.abc import Callable
from typing import Any

from .config import Config, ConfigError

# provider -> (module path, class name, pip extra)
PROVIDERS: dict[str, tuple[str, str, str]] = {
    "anthropic": ("strands.models.anthropic", "AnthropicModel", "anthropic"),
    "openai": ("strands.models.openai", "OpenAIModel", "openai"),
    "gemini": ("strands.models.gemini", "GeminiModel", "gemini"),
    "bedrock": ("strands.models", "BedrockModel", ""),
    "litellm": ("strands.models.litellm", "LiteLLMModel", "litellm"),
    "ollama": ("strands.models.ollama", "OllamaModel", "ollama"),
    "mistral": ("strands.models.mistral", "MistralModel", "mistral"),
    "llamaapi": ("strands.models.llamaapi", "LlamaAPIModel", "llamaapi"),
    "writer": ("strands.models.writer", "WriterModel", "writer"),
    "sagemaker": ("strands.models.sagemaker", "SageMakerAIModel", "sagemaker"),
}

# Providers that name the model with `model_id`; the rest use `model`. This is
# the kind of upstream detail D6 predicted would move, so it lives in one dict.
_MODEL_KWARG: dict[str, str] = {
    "anthropic": "model_id",
    "bedrock": "model_id",
    "gemini": "model_id",
    "litellm": "model_id",
    "openai": "model_id",
    "ollama": "model_id",
    "mistral": "model_id",
    "llamaapi": "model_id",
    "writer": "model_id",
    "sagemaker": "model_id",
}


def build_model(config: Config, importer: Callable[[str], Any] | None = None) -> Any:
    """Construct the configured model object.

    Args:
        config: The monitor's configuration.
        importer: Injection point for tests; defaults to ``importlib``.
    """
    provider = config.model_provider
    if provider not in PROVIDERS:
        raise ConfigError(
            f"COORD_MONITOR_MODEL_PROVIDER={provider!r} is not supported. "
            f"One of: {', '.join(sorted(PROVIDERS))}."
        )
    module_path, class_name, extra = PROVIDERS[provider]

    if importer is None:
        import importlib

        importer = importlib.import_module

    try:
        module = importer(module_path)
    except ImportError as exc:
        hint = f" Install it with: uv sync --extra {extra}" if extra else ""
        raise ConfigError(
            f"Provider {provider!r} needs {module_path}, which is not installed.{hint}"
        ) from exc

    model_class = getattr(module, class_name, None)
    if model_class is None:
        raise ConfigError(
            f"{module_path} has no {class_name}. The framework's model surface moved; "
            "update PROVIDERS in coord_monitor/models.py (ADR 0025 D6)."
        )

    kwargs: dict[str, Any] = dict(config.model_params)
    kwargs[_MODEL_KWARG.get(provider, "model")] = config.model_id
    return model_class(**kwargs)
