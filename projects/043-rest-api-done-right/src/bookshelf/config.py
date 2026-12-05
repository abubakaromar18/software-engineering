"""Runtime configuration, read once from environment variables.

Settings are an immutable value object so they can be passed explicitly into
the app factory (handy in tests) instead of being looked up globally.
"""

from __future__ import annotations

import os
from dataclasses import dataclass
from typing import Mapping

_TRUTHY = {"1", "true", "yes", "on"}
_FALSY = {"0", "false", "no", "off"}


class ConfigError(ValueError):
    """Raised when an environment variable holds an unusable value."""


def _parse_bool(name: str, raw: str) -> bool:
    value = raw.strip().lower()
    if value in _TRUTHY:
        return True
    if value in _FALSY:
        return False
    raise ConfigError(f"{name} must be a boolean (true/false), got {raw!r}")


def _parse_int(name: str, raw: str) -> int:
    try:
        return int(raw)
    except ValueError as exc:
        raise ConfigError(f"{name} must be an integer, got {raw!r}") from exc


@dataclass(frozen=True)
class Settings:
    default_page_size: int = 20
    max_page_size: int = 100
    # When true, PUT/PATCH/DELETE without If-Match are rejected with 428 so
    # clients cannot accidentally overwrite each other's changes.
    require_if_match: bool = True
    # Base URI for problem "type" members; each problem appends a slug.
    problem_base_uri: str = "https://bookshelf.example/problems/"
    seed_demo_data: bool = False
    host: str = "127.0.0.1"
    port: int = 8000

    def __post_init__(self) -> None:
        if self.default_page_size < 1:
            raise ConfigError("default_page_size must be >= 1")
        if self.max_page_size < self.default_page_size:
            raise ConfigError("max_page_size must be >= default_page_size")
        if not self.problem_base_uri.endswith("/"):
            raise ConfigError("problem_base_uri must end with '/'")

    @classmethod
    def from_env(cls, env: Mapping[str, str] | None = None) -> "Settings":
        env = os.environ if env is None else env
        defaults = cls()
        return cls(
            default_page_size=_parse_int(
                "BOOKSHELF_DEFAULT_PAGE_SIZE",
                env.get("BOOKSHELF_DEFAULT_PAGE_SIZE", str(defaults.default_page_size)),
            ),
            max_page_size=_parse_int(
                "BOOKSHELF_MAX_PAGE_SIZE",
                env.get("BOOKSHELF_MAX_PAGE_SIZE", str(defaults.max_page_size)),
            ),
            require_if_match=_parse_bool(
                "BOOKSHELF_REQUIRE_IF_MATCH",
                env.get("BOOKSHELF_REQUIRE_IF_MATCH", str(defaults.require_if_match)),
            ),
            problem_base_uri=env.get("BOOKSHELF_PROBLEM_BASE_URI", defaults.problem_base_uri),
            seed_demo_data=_parse_bool(
                "BOOKSHELF_SEED_DEMO_DATA",
                env.get("BOOKSHELF_SEED_DEMO_DATA", str(defaults.seed_demo_data)),
            ),
            host=env.get("BOOKSHELF_HOST", defaults.host),
            port=_parse_int("BOOKSHELF_PORT", env.get("BOOKSHELF_PORT", str(defaults.port))),
        )
