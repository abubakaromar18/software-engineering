# 066 · Async Web Crawler (Python asyncio)

A **polite, concurrent web crawler** built on `asyncio`, using the standard
library only. A fixed pool of worker tasks drains a frontier queue. Every
request goes through a **per-host throttle** (a concurrency cap plus a minimum
spacing between requests). `robots.txt` is fetched **once per origin** and
honoured, including `Crawl-delay`. Transient failures are retried with
**exponential backoff** and `Retry-After`.

It ships with its own **local test site** (`DemoSite`), a small asyncio HTTP
server with redirects, 404s, flaky 503s, chunked bodies and a
robots-disallowed section. The crawler is tested against it, and the server
records every request, so the tests can check *politeness* (peak
concurrency, spacing, User-Agent, fetch-once) as well as the results.

> Scope and safety: the HTTP client speaks plain `http` only, and by default
> the crawler stays on the start URL's origin. It is meant for
> `localhost`, dev servers and sites you own, not for crawling third parties.

## What it shows

| Concept | Where |
|---|---|
| **Worker pool over an `asyncio.Queue`.** `concurrency` tasks `get()` jobs. A job is `task_done()`'d only *after* its links are scheduled, so `queue.join()` returns exactly when nothing is queued and nothing is in progress. Then the idle workers are cancelled and awaited, and no tasks leak (tested). | `crawler.py` · `Crawler.crawl`, `_worker` |
| **Lock-free shared state.** The seen set, the page budget and the report are mutated only between `await`s, and asyncio switches tasks only at `await`. So they need no locks. The one subtle spot is dedup across the robots lookup: a URL is marked seen *before* `await`ing robots, so two workers cannot both schedule it. | `Crawler._schedule` |
| **Global vs per-host limits.** `concurrency` bounds total work. `HostThrottle` bounds load on each server: an `asyncio.Semaphore(per_host)` per host, plus spacing of request *starts* under a FIFO `asyncio.Lock`. The spacing uses the delay *current at wait time*, so a `Crawl-delay` learned from the robots.txt response still spaces the very next request. | `throttle.py` |
| **Single-flight cache.** Fifty workers that discover a new origin at once cause **one** robots.txt fetch. The first caller stores a `Task` in the cache, and everyone awaits it through `asyncio.shield`, so one cancelled waiter cannot cancel the shared load. | `robots.py` · `RobotsCache.policy_for` |
| **RFC 9309 status policy.** 2xx: parse. 4xx: no rules (allow all). 5xx or network error: assume complete disallow. Redirects are followed up to 5 hops. Parsing itself is delegated to `urllib.robotparser`. | `RobotsCache._from_response` |
| **Retries with backoff.** 429/5xx and retryable `FetchError`s (timeouts, resets) are retried `max_retries` times. The delay is `base·2ⁿ⁻¹`, or `Retry-After`, capped at `max_retry_delay`. The backoff sleep happens *outside* the host slot, so a retrying page does not block its host. `sleep` is injected, so the schedule is asserted exactly. | `Crawler._fetch_with_retries`, `_backoff` |
| **Errors as data.** The fetcher raises one exception type, `FetchError(retryable=…)`. The engine turns every outcome into a `PageResult`, and an unexpected bug while processing one page is logged and recorded instead of wedging `join()`. | `http.py`, `Crawler._worker` |
| **URL canonicalisation for dedup.** Lowercase scheme and host, drop the default port, userinfo and fragment, remove dot segments (RFC 3986 §5.2.4). `http://Site:80/blog/../about#x` and `/about` produce one key. | `urls.py` |
| **Crawler hygiene.** Honours `<a rel=nofollow>`, `<meta name=robots content=nofollow/none>` and `<base href>`. Only HTML is parsed. Scope is limited to allowed origins (off-site links are counted, never fetched). Has a hard `max_pages` budget and a `max_depth` limit. A redirect is not a step deeper. Redirect loops end via dedup. | `links.py`, `Crawler._schedule` |
| **Ports and adapters.** The engine depends on a `Fetcher` protocol, not on a socket. `HttpFetcher` is the real adapter. Tests also use a `FakeFetcher` for exact failure scripts. | `http.Fetcher` |
| **A test double for the internet.** `DemoSite` makes routes data (`Route(status, body, delay, chunked, fail_first)`) and records `(path, user_agent, time)` for every request, plus peak in-flight connections. | `demosite.py` |

## Architecture

```mermaid
flowchart LR
  subgraph engine["Crawler"]
    Q[["frontier<br/>asyncio.Queue"]]
    W1[worker 1] & W2[worker 2] & Wn[worker N]
    S["_schedule<br/>depth · scope · seen ·<br/>robots · budget"]
  end
  Q --> W1 & W2 & Wn
  W1 & W2 & Wn -->|"_polite_fetch"| T["HostThrottle<br/>semaphore per host<br/>+ start spacing"]
  T --> F["Fetcher<br/>(HttpFetcher)"]
  F -->|Response / FetchError| W1
  W1 -->|"extract_links()"| S
  S -->|put_nowait| Q
  S -->|"policy_for(origin)"| R["RobotsCache<br/>single-flight"]
  R -->|robots.txt via| T
  W1 & W2 & Wn -->|PageResult| Rep[(CrawlReport)]
```

```
src/crawler/
  config.py    CrawlConfig: frozen, validated once
  urls.py      normalize(), origin_of(), host_key()       pure
  links.py     extract_links() on html.parser             pure
  http.py      Fetcher protocol, HttpFetcher, Response    asyncio streams
  throttle.py  HostThrottle                               asyncio primitives
  robots.py    RobotsCache, RobotsPolicy
  crawler.py   Crawler engine
  report.py    PageResult, CrawlReport (summary / JSON)
  demosite.py  DemoSite test server + demo_routes()
  cli.py       crawl | demo | serve
```

### Design decisions and trade-offs

- **Our own ~170-line HTTP client instead of `aiohttp`.** It keeps the project
  dependency-free and makes the I/O visible: framing (`Content-Length`,
  chunked, read-to-EOF), a body-size cap and timeouts are all on one
  screen. The cost is no TLS, no keep-alive and no compression. Because the
  engine only sees the `Fetcher` protocol, an `aiohttp` adapter could replace
  it without touching the engine.
- **Redirects are returned, not followed.** The crawler treats each `Location`
  as a newly discovered link, so scope, robots, dedup and budget apply to
  every hop. A client that followed redirects silently could leave scope.
- **Robots is checked at schedule time, not fetch time.** Disallowed URLs never
  enter the queue or use up the page budget, and the budget check stays
  synchronous and exact. The cost is that `_schedule` awaits, which is why
  "mark seen first" matters.
- **Politeness spaces request *starts*, not completions.** This is simpler, and
  with `per_host=1` it matches the usual "one request every N seconds"
  reading of `Crawl-delay`. `max_crawl_delay` (default 60 s) stops a hostile
  robots.txt from stalling the crawl.
- **5xx robots.txt means disallow all** (RFC 9309). This is safe for the
  server, but a broken robots.txt hides the whole site. The report's policy
  source makes that visible in logs.
- **Deterministic backoff without jitter.** Tests can assert the exact
  schedule. A crawler with many instances should add full jitter so that
  retries spread out.
- **The stdlib robots parser** accepts only whole-second `Crawl-delay` values
  and does not support `*`/`$` path wildcards. That is fine for a teaching
  crawler. A production crawler would use a full RFC 9309 parser.

## Build, run, test

Requires Python ≥ 3.11 and no runtime dependencies.

```bash
make install        # pip install -e '.[dev]'  (pytest, mypy, ruff)
make test           # 77 tests, ~2 s, all against 127.0.0.1
make typecheck      # mypy --strict
make lint           # ruff
make demo           # start the demo site and crawl it
make serve          # serve the demo site on :8000 for manual crawling
```

Without installing anything except pytest:

```bash
python3 -m pytest
PYTHONPATH=src python3 -m crawler demo
PYTHONPATH=src python3 -m crawler serve --port 8000 --crawl-delay 1 &
PYTHONPATH=src python3 -m crawler crawl http://127.0.0.1:8000/ --per-host 1 --max-pages 20 --json
```

The async tests need no `pytest-asyncio`: `tests/conftest.py` runs each
`async def` test in a fresh `asyncio.run` with a 10 s safety timeout, so a
deadlock fails one test instead of hanging the suite.

### Example output

```text
$ PYTHONPATH=src python3 -m crawler demo
Crawled http://127.0.0.1:PORT/ in 0.01s
  pages fetched      : 14
  status codes       : 200 x12, 301 x1, 404 x1
  blocked by robots  : 1
  out-of-scope links : 1

  [200] d=0 http://127.0.0.1:PORT/  (10 links)
  [200] d=1 http://127.0.0.1:PORT/about  (2 links)
  [200] d=1 http://127.0.0.1:PORT/blog/  (6 links)
  [200] d=1 http://127.0.0.1:PORT/chunked  (1 link)
  [200] d=1 http://127.0.0.1:PORT/feed.txt  (text/plain)
  [200] d=1 http://127.0.0.1:PORT/flaky  (1 link, 3 attempts)
  [404] d=1 http://127.0.0.1:PORT/missing  (broken)
  [301] d=1 http://127.0.0.1:PORT/old-about  (-> http://127.0.0.1:PORT/about)
  [200] d=2 http://127.0.0.1:PORT/blog/post-1  (2 links)
  ...
  [200] d=3 http://127.0.0.1:PORT/archive  (0 links)
```

`/private/admin` (robots-disallowed), `/login` (`rel=nofollow`),
`/never-linked` (behind a `meta robots nofollow` page) and the external link
are never requested. The exit code is `1` when any page failed, so the CLI
also works as a broken-link checker in a dev workflow.

### What the tests pin down

- **Politeness:** peak in-flight connections never exceed `per_host`. A
  robots `Crawl-delay` spaces requests. Every page and `robots.txt` is fetched
  exactly once, even with 16 workers. The configured User-Agent is sent on
  every request.
- **Limits:** `max_pages` is exact under concurrency, `max_depth` holds, and
  scope can be extended to a second origin, which gets its own robots.txt.
- **Failure handling:** a flaky page succeeds on attempt 3. A persistent 503
  gives up after `max_retries`. The backoff schedule `[1, 5 (Retry-After 7,
  capped), 4]` is asserted exactly. Redirect loops terminate. An exception
  in one page does not stop the crawl.
- **HTTP client:** chunked and unframed bodies, the body-size cap, timeouts,
  refused connections, garbage responses and charsets.
- **Robots:** rules, status policy, redirects, single-flight under 50
  concurrent lookups, and cancellation safety.

## Possible extensions

- An `aiohttp`/`httpx` `Fetcher` adapter for TLS, keep-alive and HTTP/2.
- Persistent frontier and seen set (SQLite) so a crawl can resume after a restart.
- `sitemap.xml` discovery, and `ETag`/`Last-Modified` for incremental re-crawls.
- Priority frontier (best-first by depth or score) instead of FIFO BFS.
- Adaptive per-host delay driven by observed latency and error rate (AIMD).
- Content-hash near-duplicate detection (SimHash) across different URLs.
