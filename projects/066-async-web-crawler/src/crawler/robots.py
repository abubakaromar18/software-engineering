"""robots.txt handling: fetch once per origin, cache, and answer ``can_fetch``.

Parsing is delegated to :mod:`urllib.robotparser`; this module adds the
parts the standard library leaves to the caller: *asynchronous* fetching,
a per-origin cache with single-flight loading (fifty workers that discover
a new host at once cause one robots.txt request, not fifty), redirect
following, and the status-code policy from RFC 9309.
"""

from __future__ import annotations

import asyncio
import logging
from collections.abc import Awaitable, Callable
from dataclasses import dataclass
from urllib.robotparser import RobotFileParser

from .http import FetchError, Response
from .urls import normalize, origin_of

log = logging.getLogger(__name__)

FetchFn = Callable[[str], Awaitable[Response]]
_MAX_REDIRECTS = 5


@dataclass(frozen=True, slots=True)
class RobotsPolicy:
    """The rules for one origin: either a parsed robots.txt or a blanket verdict."""

    source: str
    """How the policy was decided, for logs and reports: ``"robots.txt"``,
    ``"HTTP 404 (allow all)"``, ``"unreachable (disallow all)"`` and so on."""
    parser: RobotFileParser | None = None
    verdict: bool | None = None
    """Set instead of ``parser`` when no usable robots.txt exists."""

    @classmethod
    def from_text(cls, text: str) -> RobotsPolicy:
        parser = RobotFileParser()
        parser.parse(text.splitlines())
        return cls("robots.txt", parser=parser)

    @classmethod
    def blanket(cls, allow: bool, reason: str) -> RobotsPolicy:
        return cls(f"{reason} ({'allow' if allow else 'disallow'} all)", verdict=allow)

    def can_fetch(self, user_agent: str, url: str) -> bool:
        if self.parser is None:
            return bool(self.verdict)
        return self.parser.can_fetch(user_agent, url)

    def crawl_delay(self, user_agent: str) -> float | None:
        """``Crawl-delay`` for ``user_agent``. The stdlib parser accepts whole seconds only."""
        if self.parser is None:
            return None
        delay = self.parser.crawl_delay(user_agent)
        return float(delay) if delay is not None else None


class RobotsCache:
    def __init__(self, fetch: FetchFn) -> None:
        self._fetch = fetch
        self._loading: dict[str, asyncio.Task[RobotsPolicy]] = {}

    async def policy_for(self, url: str) -> RobotsPolicy:
        origin = origin_of(url)
        task = self._loading.get(origin)
        if task is None:
            # No await between the lookup and the insert, so this is atomic
            # with respect to other coroutines: exactly one load per origin.
            task = asyncio.ensure_future(self._load(origin))
            self._loading[origin] = task
        # shield: a worker cancelled while waiting must not cancel the shared load.
        return await asyncio.shield(task)

    async def _load(self, origin: str) -> RobotsPolicy:
        url = f"{origin}/robots.txt"
        for _ in range(_MAX_REDIRECTS + 1):
            try:
                response = await self._fetch(url)
            except FetchError as exc:
                log.warning("robots.txt for %s unreachable (%s); disallowing all", origin, exc)
                return RobotsPolicy.blanket(False, "unreachable")
            if response.is_redirect:
                target = normalize(response.headers["location"], url)
                if target is None:
                    return RobotsPolicy.blanket(True, "unusable redirect")
                url = target
                continue
            return self._from_response(response)
        return RobotsPolicy.blanket(True, "too many redirects")

    @staticmethod
    def _from_response(response: Response) -> RobotsPolicy:
        status = response.status
        if 200 <= status < 300:
            return RobotsPolicy.from_text(response.text())
        if 400 <= status < 500:
            # RFC 9309 2.3.1.3: "unavailable" robots.txt means no restrictions.
            return RobotsPolicy.blanket(True, f"HTTP {status}")
        # 5xx (and anything odd): "unreachable" means assume complete disallow.
        return RobotsPolicy.blanket(False, f"HTTP {status}")
