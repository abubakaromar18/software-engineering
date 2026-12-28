"""Per-host politeness: a concurrency cap plus a minimum spacing between requests.

The global worker count bounds how much work the crawler does; this module
bounds how hard any *one* server is hit, which is what politeness is about.
"""

from __future__ import annotations

import asyncio
import time
from collections.abc import AsyncIterator, Awaitable, Callable
from contextlib import asynccontextmanager
from dataclasses import dataclass, field

Clock = Callable[[], float]
Sleep = Callable[[float], Awaitable[None]]


@dataclass
class _HostState:
    semaphore: asyncio.Semaphore
    delay: float
    lock: asyncio.Lock = field(default_factory=asyncio.Lock)
    last_start: float | None = None


class HostThrottle:
    """Hands out request slots per host.

    ``slot(host)`` waits until (a) fewer than ``per_host`` requests to that
    host are in flight and (b) at least ``delay`` seconds have passed since
    the previous request to that host *started*. The spacing is computed
    under a FIFO ``asyncio.Lock`` so waiters are served in arrival order and
    two requests can never claim the same start time.

    ``clock`` and ``sleep`` are injectable so tests can check the schedule
    without real waiting.
    """

    def __init__(
        self,
        per_host: int,
        delay: float,
        *,
        clock: Clock = time.monotonic,
        sleep: Sleep = asyncio.sleep,
    ) -> None:
        self._per_host = per_host
        self._default_delay = delay
        self._clock = clock
        self._sleep = sleep
        self._hosts: dict[str, _HostState] = {}

    def _state(self, host: str) -> _HostState:
        state = self._hosts.get(host)
        if state is None:
            state = _HostState(asyncio.Semaphore(self._per_host), self._default_delay)
            self._hosts[host] = state
        return state

    def set_min_delay(self, host: str, delay: float) -> None:
        """Raise the spacing for ``host`` (e.g. from robots.txt ``Crawl-delay``); never lowers it."""
        state = self._state(host)
        state.delay = max(state.delay, delay)

    def delay_for(self, host: str) -> float:
        return self._state(host).delay

    @asynccontextmanager
    async def slot(self, host: str) -> AsyncIterator[None]:
        state = self._state(host)
        async with state.semaphore:
            async with state.lock:
                # Spacing is derived from the *current* delay at wait time, so a
                # Crawl-delay learned after a request started still applies to the next one.
                if state.last_start is not None:
                    wait = state.last_start + state.delay - self._clock()
                    if wait > 0:
                        await self._sleep(wait)
                state.last_start = self._clock()
            yield
