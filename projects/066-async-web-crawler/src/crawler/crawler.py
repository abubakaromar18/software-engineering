"""The crawl engine: a frontier queue drained by a fixed pool of worker tasks.

Concurrency model
-----------------
* ``config.concurrency`` worker tasks pull jobs from one ``asyncio.Queue``.
* Every fetch goes through :class:`HostThrottle`, which caps in-flight
  requests *per host* and spaces their start times.
* Completion is detected with ``Queue.join()``: each job is ``task_done()``'d
  only after its links have been scheduled, so the unfinished-task count
  reaches zero exactly when no job is queued and no worker is busy. Then
  the idle workers are cancelled.

All bookkeeping (the seen set, the page budget, the report) is mutated only
between ``await`` points, so it needs no locks: asyncio switches tasks
only at ``await``.
"""

from __future__ import annotations

import asyncio
import logging
import time
from collections.abc import Awaitable, Callable, Iterable
from dataclasses import dataclass

from .config import CrawlConfig
from .http import Fetcher, FetchError, HttpFetcher, Response
from .links import extract_links
from .report import CrawlReport, PageResult
from .robots import RobotsCache
from .throttle import HostThrottle
from .urls import host_key, normalize, origin_of

log = logging.getLogger(__name__)

RETRYABLE_STATUSES = frozenset({429, 500, 502, 503, 504})
HTML_TYPES = frozenset({"text/html", "application/xhtml+xml"})


@dataclass(frozen=True, slots=True)
class _Job:
    url: str
    depth: int


class Crawler:
    """Crawls the origins allowed by a :class:`CrawlConfig` and returns a :class:`CrawlReport`.

    Collaborators are injected so tests can substitute them: ``fetcher`` (any
    :class:`Fetcher`), ``throttle``, and the ``sleep``/``clock`` used for retry
    backoff and timing.
    """

    def __init__(
        self,
        config: CrawlConfig,
        *,
        fetcher: Fetcher | None = None,
        throttle: HostThrottle | None = None,
        sleep: Callable[[float], Awaitable[None]] = asyncio.sleep,
        clock: Callable[[], float] = time.monotonic,
    ) -> None:
        self.config = config
        self._fetcher = fetcher or HttpFetcher(
            user_agent=config.user_agent, timeout=config.timeout, max_body_bytes=config.max_body_bytes
        )
        self._throttle = throttle or HostThrottle(config.per_host_concurrency, config.delay)
        self._robots = RobotsCache(self._polite_fetch)
        self._sleep = sleep
        self._clock = clock
        self._used = False
        # Per-crawl state, initialised in crawl().
        self._queue: asyncio.Queue[_Job] = asyncio.Queue()
        self._seen: set[str] = set()
        self._scheduled = 0
        self._report = CrawlReport(config.start_url)

    async def crawl(self) -> CrawlReport:
        if self._used:
            raise RuntimeError("a Crawler instance runs one crawl; create a new one")
        self._used = True
        started = self._clock()
        workers = [
            asyncio.create_task(self._worker(), name=f"crawler-worker-{i}") for i in range(self.config.concurrency)
        ]
        try:
            await self._schedule([self.config.start_url], depth=0)
            await self._queue.join()
        finally:
            for worker in workers:
                worker.cancel()
            await asyncio.gather(*workers, return_exceptions=True)
            self._report.duration = self._clock() - started
        return self._report

    # -- frontier -------------------------------------------------------------

    async def _schedule(self, urls: Iterable[str], depth: int) -> None:
        """Queue every URL that passes depth, scope, dedup, robots and budget checks."""
        cfg = self.config
        for url in urls:
            if depth > cfg.max_depth:
                return
            if origin_of(url) not in cfg.allowed_origins:
                self._report.out_of_scope += 1
                continue
            if url in self._seen:
                continue
            # Mark as seen *before* awaiting robots, so a concurrent worker
            # that finds the same link does not schedule it too.
            self._seen.add(url)
            if cfg.respect_robots and not await self._allowed_by_robots(url):
                self._report.blocked_by_robots.append(url)
                continue
            if self._scheduled >= cfg.max_pages:
                self._report.budget_exhausted = True
                continue
            self._scheduled += 1
            self._queue.put_nowait(_Job(url, depth))

    async def _allowed_by_robots(self, url: str) -> bool:
        policy = await self._robots.policy_for(url)
        delay = policy.crawl_delay(self.config.user_agent)
        if delay is not None:
            self._throttle.set_min_delay(host_key(url), min(delay, self.config.max_crawl_delay))
        return policy.can_fetch(self.config.user_agent, url)

    # -- workers --------------------------------------------------------------

    async def _worker(self) -> None:
        while True:
            job = await self._queue.get()
            try:
                await self._process(job)
            except Exception as exc:  # a bug in one page must not wedge the whole crawl
                log.exception("unexpected error processing %s", job.url)
                self._report.pages.append(
                    PageResult(job.url, job.depth, None, attempts=0, elapsed=0.0, error=f"internal error: {exc!r}")
                )
            finally:
                self._queue.task_done()

    async def _polite_fetch(self, url: str) -> Response:
        async with self._throttle.slot(host_key(url)):
            return await self._fetcher.fetch(url)

    async def _process(self, job: _Job) -> None:
        started = self._clock()
        response, attempts, error = await self._fetch_with_retries(job.url)
        elapsed = self._clock() - started

        if response is None:
            self._record(job, None, attempts, elapsed, error=error)
            return
        if response.is_redirect:
            target = normalize(response.headers["location"], job.url)
            self._record(job, response, attempts, elapsed, redirect_to=target)
            if target is not None:
                await self._schedule([target], job.depth)  # a redirect is not a step deeper
            return
        if 200 <= response.status < 300 and response.content_type in HTML_TYPES:
            extracted = extract_links(response.text(), job.url)
            self._record(job, response, attempts, elapsed, links_found=len(extracted.links))
            await self._schedule(extracted.links, job.depth + 1)
            return
        self._record(job, response, attempts, elapsed)

    async def _fetch_with_retries(self, url: str) -> tuple[Response | None, int, str | None]:
        """Fetch ``url``, retrying transient failures with exponential backoff.

        Returns ``(response, attempts, error)``; exactly one of response/error is set.
        The backoff sleep happens *outside* the host slot, so a retrying page
        does not block other requests to the same host.
        """
        attempt = 0
        while True:
            attempt += 1
            can_retry = attempt <= self.config.max_retries
            try:
                response = await self._polite_fetch(url)
            except FetchError as exc:
                if exc.retryable and can_retry:
                    await self._sleep(self._backoff(attempt, None))
                    continue
                return None, attempt, str(exc)
            if response.status in RETRYABLE_STATUSES and can_retry:
                await self._sleep(self._backoff(attempt, response.headers.get("retry-after")))
                continue
            return response, attempt, None

    def _backoff(self, attempt: int, retry_after: str | None) -> float:
        """``base * 2^(attempt-1)``, or the server's ``Retry-After`` seconds; capped either way."""
        cfg = self.config
        if retry_after is not None and retry_after.strip().isdigit():
            return min(float(retry_after), cfg.max_retry_delay)
        return min(cfg.retry_base_delay * 2.0 ** (attempt - 1), cfg.max_retry_delay)

    def _record(
        self,
        job: _Job,
        response: Response | None,
        attempts: int,
        elapsed: float,
        *,
        error: str | None = None,
        links_found: int = 0,
        redirect_to: str | None = None,
    ) -> None:
        result = PageResult(
            url=job.url,
            depth=job.depth,
            status=response.status if response else None,
            attempts=attempts,
            elapsed=round(elapsed, 4),
            content_type=response.content_type if response else "",
            links_found=links_found,
            redirect_to=redirect_to,
            error=error,
        )
        log.info("[%s] %s", result.status or "ERR", job.url)
        self._report.pages.append(result)
