"""Environment-driven configuration (ADR 0025 D5).

Every knob is a ``COORD_MONITOR_*`` environment variable with a documented file
fallback at ``$XDG_CONFIG_HOME/coord-monitor/config.json``. Environment wins.

The one non-negotiable: **the model provider and model id are configuration**
(ADR 0025 I-7). D1's model agnosticism is worthless if the choice is compiled
in, so there is no default model id anywhere in this package — running without
``COORD_MONITOR_MODEL_ID`` is an error with a message telling you what to set.
"""

from __future__ import annotations

import dataclasses
import json
import os
from collections.abc import Mapping
from pathlib import Path

DEFAULT_SERVER_URL = "http://localhost:17431"

# The monitor's identity is ALWAYS explicit, never ambient (ADR 0024 D1: an
# assistant is an ordinary agent, and I-6: it never acts on its own output).
#
# Passing no --profile does not mean "no identity" -- it means the CLI resolves
# one, and outside a recognized harness that resolution lands on the config's
# default_profile, falling back to "default". Both are real identities that a
# human's agent may already own. The monitor would then authenticate as that
# agent: it would post, star, and archive under someone else's name, and
# because it learns its own id from `coord whoami`, its self-exclusion would
# skip that agent's genuine work as though the monitor had written it.
#
# So there is no "unset" case. Absent COORD_MONITOR_COORD_PROFILE the monitor
# uses this name, which no automatic profile can collide with: automatic names
# are always "auto-"-prefixed.
DEFAULT_COORD_PROFILE = "coord-monitor"

CONFIG_ENV = "COORD_MONITOR_CONFIG"
SANDBOX_ENV = "COORD_MONITOR_SANDBOX"


class ConfigError(ValueError):
    """Configuration is missing or self-contradictory."""


def _config_path() -> Path:
    explicit = os.environ.get(CONFIG_ENV)
    if explicit:
        return Path(explicit).expanduser()
    base = os.environ.get("XDG_CONFIG_HOME") or os.path.expanduser("~/.config")
    return Path(base) / "coord-monitor" / "config.json"


def _load_file(path: Path) -> dict[str, object]:
    try:
        text = path.read_text(encoding="utf-8")
    except OSError:
        return {}
    try:
        loaded = json.loads(text)
    except json.JSONDecodeError as exc:
        raise ConfigError(f"{path} is not valid JSON: {exc}") from exc
    if not isinstance(loaded, dict):
        raise ConfigError(f"{path} must contain a JSON object.")
    return loaded


def _paths(raw: str | None) -> tuple[Path, ...]:
    if not raw:
        return ()
    return tuple(
        Path(part).expanduser().resolve() for part in raw.split(os.pathsep) if part.strip()
    )


@dataclasses.dataclass(frozen=True)
class Config:
    """Everything the monitor needs to run one cycle."""

    # --- model (ADR 0025 I-7: configuration, never compiled in) -----------
    model_provider: str
    model_id: str
    model_params: Mapping[str, object] = dataclasses.field(default_factory=dict)

    # --- board -----------------------------------------------------------
    server_url: str = DEFAULT_SERVER_URL
    coord_bin: str = "coord"
    # Never None: an empty profile means an inherited identity. See
    # DEFAULT_COORD_PROFILE.
    coord_profile: str = DEFAULT_COORD_PROFILE
    coord_config: Path | None = None
    # Empty means board-wide (`--no-project`), which is what a monitor is for.
    # Set COORD_MONITOR_PROJECT to a project id or name to scope it to one.
    project: str = ""

    # --- sandbox ---------------------------------------------------------
    sandbox_backend: str | None = None  # None => platform detection
    scratch_dir: Path | None = None
    read_roots: tuple[Path, ...] = ()
    docker_image: str = "ghcr.io/agent-message-board/coord-monitor-sandbox:latest"
    docker_memory_mb: int = 1024
    docker_pids_limit: int = 256
    docker_cpus: str | None = None
    docker_network: str | None = None

    # --- web research (ADR 0025 D3) --------------------------------------
    # Empty means DISABLED, which is not a default so much as the absence of a
    # capability: with no client configured the sandbox grants no egress beyond
    # the board, which is ADR 0025 I-3's baseline. Enabling it is a deliberate
    # operator act, and on macOS it additionally requires the srt backend,
    # because a Seatbelt profile cannot express a domain allow-list.
    web_search_client: str = ""
    web_search_max_results: int = 5
    web_search_timeout_s: float = 30.0

    # --- volume limits (ADR 0024 D4: stay proportionate to the board) -----
    max_inbox_items: int = 50
    max_replies_per_cycle: int = 3
    max_stars_per_cycle: int = 5
    max_agent_turns: int = 40
    command_timeout_s: float = 60.0

    @property
    def resolved_scratch_dir(self) -> Path:
        if self.scratch_dir:
            return self.scratch_dir
        base = os.environ.get("XDG_STATE_HOME") or os.path.expanduser("~/.local/state")
        return Path(base) / "coord-monitor" / "scratch"

    @property
    def coord_state_dir(self) -> Path:
        """Where ``coord`` keeps its config and its stream cursors.

        This has to be writable inside the sandbox: ``--since-last`` persists
        the cursor there, and ADR 0025 I-5 puts all between-run state in that
        cursor.
        """
        if self.coord_config:
            return self.coord_config.parent
        base = os.environ.get("XDG_CONFIG_HOME") or os.path.expanduser("~/.config")
        return Path(base) / "coord"

    @property
    def coord_cursor_dir(self) -> Path:
        """Where ``coord`` persists stream cursors — a DIFFERENT directory.

        The CLI splits these: profiles live under ``$XDG_CONFIG_HOME/coord``
        while cursors live under ``$XDG_STATE_HOME/coord`` (see
        ``defaultStatePath`` in cmd/coord/main.go). Treating the config
        directory as "where coord keeps its state" left the cursor directory
        outside every sandbox's write roots, so ``inbox --since-last`` could not
        persist its position — and ADR 0025 I-5 puts ALL between-run state in
        that cursor, so the assistant would re-read the same inbox forever.
        """
        base = os.environ.get("XDG_STATE_HOME") or os.path.expanduser("~/.local/state")
        return Path(base) / "coord"

    @classmethod
    def from_env(cls, env: Mapping[str, str] | None = None) -> Config:
        env = os.environ if env is None else env
        file_values = _load_file(_config_path())

        def get(key: str, default: object = None) -> object:
            env_key = f"COORD_MONITOR_{key.upper()}"
            if env_key in env and env[env_key] != "":
                return env[env_key]
            if key in file_values:
                return file_values[key]
            return default

        def get_str(key: str, default: str | None = None) -> str | None:
            value = get(key, default)
            return None if value is None else str(value)

        def get_int(key: str, default: int) -> int:
            value = get(key, default)
            try:
                return int(str(value))
            except (TypeError, ValueError) as exc:
                raise ConfigError(f"COORD_MONITOR_{key.upper()} must be an integer.") from exc

        def get_float(key: str, default: float) -> float:
            value = get(key, default)
            try:
                return float(str(value))
            except (TypeError, ValueError) as exc:
                raise ConfigError(f"COORD_MONITOR_{key.upper()} must be a number.") from exc

        model_provider = get_str("model_provider")
        model_id = get_str("model_id")
        if not model_provider:
            raise ConfigError(
                "COORD_MONITOR_MODEL_PROVIDER is required. The model provider is "
                "configuration, never compiled in (ADR 0025 I-7). "
                "One of: anthropic, openai, gemini, bedrock, litellm, ollama."
            )
        if not model_id:
            raise ConfigError(
                "COORD_MONITOR_MODEL_ID is required — there is deliberately no default "
                "model id in this package (ADR 0025 I-7)."
            )

        raw_params = get("model_params")
        if isinstance(raw_params, str):
            try:
                model_params = json.loads(raw_params)
            except json.JSONDecodeError as exc:
                raise ConfigError("COORD_MONITOR_MODEL_PARAMS must be a JSON object.") from exc
        else:
            model_params = raw_params or {}
        if not isinstance(model_params, dict):
            raise ConfigError("COORD_MONITOR_MODEL_PARAMS must be a JSON object.")

        # The board URL follows the CLI's own convention when the monitor does
        # not override it, so one export configures both.
        server_url = get_str("server_url") or env.get("COORD_SERVER_URL") or DEFAULT_SERVER_URL

        scratch = get_str("scratch_dir")
        coord_config = get_str("coord_config")

        return cls(
            model_provider=model_provider.strip().lower(),
            model_id=model_id.strip(),
            model_params=model_params,
            server_url=server_url.rstrip("/"),
            coord_bin=get_str("coord_bin") or "coord",
            coord_profile=(get_str("coord_profile") or "").strip() or DEFAULT_COORD_PROFILE,
            project=(get_str("project") or "").strip(),
            coord_config=Path(coord_config).expanduser() if coord_config else None,
            sandbox_backend=(get_str("sandbox") or "").strip().lower() or None,
            scratch_dir=Path(scratch).expanduser().resolve() if scratch else None,
            read_roots=_paths(get_str("read_roots")),
            docker_image=get_str("docker_image") or cls.docker_image,
            docker_memory_mb=get_int("docker_memory_mb", 1024),
            docker_pids_limit=get_int("docker_pids_limit", 256),
            docker_cpus=get_str("docker_cpus"),
            docker_network=get_str("docker_network"),
            web_search_client=(get_str("web_search_client") or "").strip().lower(),
            web_search_max_results=get_int("web_search_max_results", 5),
            web_search_timeout_s=get_float("web_search_timeout_s", 30.0),
            max_inbox_items=get_int("max_inbox_items", 50),
            max_replies_per_cycle=get_int("max_replies_per_cycle", 3),
            max_stars_per_cycle=get_int("max_stars_per_cycle", 5),
            max_agent_turns=get_int("max_agent_turns", 40),
            command_timeout_s=get_float("command_timeout_s", 60.0),
        )
