"""Crawl configuration: one immutable object, validated once, passed everywhere."""

from __future__ import annotations

from dataclasses import dataclass, field

from .urls import normalize, origin_of


class ConfigError(ValueError):
    """Raised when a configuration value is out of range or inconsistent."""


@dataclass(frozen=True, slots=True)
class CrawlConfig:
    """Everything that tunes a crawl.

    Limits come in two kinds: *global* limits on total work (``max_pages``,
    ``max_depth``, ``concurrency``) and *per-host* politeness limits
    (``per_host_concurrency``, ``delay``) that protect the site being crawled.
    """

    start_url: str
    max_pages: int = 100
    max_depth: int = 5
    concurrency: int = 8
    per_host_concurrency: int = 2
    delay: float = 0.0
    """Minimum seconds between the starts of two requests to the same host.
    A robots.txt ``Crawl-delay`` raises this for its host, never lowers it."""
    timeout: float = 10.0
    max_retries: int = 2
    retry_base_delay: float = 0.5
    max_retry_delay: float = 30.0
    max_body_bytes: int = 2_000_000
    max_crawl_delay: float = 60.0
    """Upper bound on a robots.txt ``Crawl-delay``, so one host cannot stall the crawl indefinitely."""
    user_agent: str = "PoliteCrawler/1.0 (+educational; localhost only)"
    respect_robots: bool = True
    allowed_origins: frozenset[str] = field(default_factory=frozenset)
    """Origins (``scheme://host:port``) the crawler may visit. Empty means
    "only the start URL's origin"."""

    def __post_init__(self) -> None:
        normalized = normalize(self.start_url)
        if normalized is None:
            raise ConfigError(f"start_url must be an absolute http URL, got {self.start_url!r}")
        object.__setattr__(self, "start_url", normalized)
        if not self.allowed_origins:
            object.__setattr__(self, "allowed_origins", frozenset({origin_of(normalized)}))

        positive = {
            "max_pages": self.max_pages,
            "concurrency": self.concurrency,
            "per_host_concurrency": self.per_host_concurrency,
            "timeout": self.timeout,
            "max_body_bytes": self.max_body_bytes,
        }
        for name, value in positive.items():
            if value <= 0:
                raise ConfigError(f"{name} must be > 0, got {value}")
        non_negative = {
            "max_depth": self.max_depth,
            "delay": self.delay,
            "max_retries": self.max_retries,
            "retry_base_delay": self.retry_base_delay,
            "max_retry_delay": self.max_retry_delay,
            "max_crawl_delay": self.max_crawl_delay,
        }
        for name, value in non_negative.items():
            if value < 0:
                raise ConfigError(f"{name} must be >= 0, got {value}")
        if not self.user_agent.strip():
            raise ConfigError("user_agent must not be empty")
