import asyncio
from dataclasses import replace

import pytest

from crawler import CrawlConfig, Crawler, FetchError, Response
from crawler.demosite import DemoSite, Route, demo_routes


def config(url: str, **overrides: object) -> CrawlConfig:
    base = CrawlConfig(start_url=url, retry_base_delay=0.0, timeout=2.0)
    return replace(base, **overrides)  # type: ignore[arg-type]


def paths(report, site: DemoSite) -> set[str]:
    return {p.url.removeprefix(site.url) for p in report.pages}


# -- end-to-end against the demo site ----------------------------------------


async def test_full_crawl_of_demo_site() -> None:
    async with DemoSite(demo_routes(posts=3)) as site:
        report = await Crawler(config(site.url + "/")).crawl()

    assert paths(report, site) == {
        "/", "/about", "/blog/", "/old-about", "/missing", "/flaky", "/chunked", "/feed.txt",
        "/blog/post-1", "/blog/post-2", "/blog/post-3", "/archive",
    }  # fmt: skip
    by_path = {p.url.removeprefix(site.url): p for p in report.pages}
    assert by_path["/old-about"].redirect_to == site.url + "/about"
    assert by_path["/missing"].status == 404
    assert by_path["/flaky"].status == 200 and by_path["/flaky"].attempts == 3
    assert by_path["/chunked"].links_found == 1
    assert by_path["/archive"].links_found == 0  # meta robots nofollow
    assert report.blocked_by_robots == [site.url + "/private/admin"]
    assert report.out_of_scope == 1  # http://example.invalid/
    assert not report.budget_exhausted


async def test_every_page_is_fetched_exactly_once() -> None:
    async with DemoSite(demo_routes(posts=5)) as site:
        await Crawler(config(site.url + "/", concurrency=16)).crawl()
    counts = {}
    for request in site.requests:
        counts[request.path] = counts.get(request.path, 0) + 1
    assert counts.pop("/flaky") == 3  # two 503s, then success
    assert set(counts.values()) == {1}, counts
    assert counts["/robots.txt"] == 1
    for never in ("/private/admin", "/login", "/never-linked", "/never-crawled"):
        assert never not in counts


async def test_user_agent_is_sent_on_every_request() -> None:
    async with DemoSite(demo_routes()) as site:
        await Crawler(config(site.url + "/", user_agent="UnitTestBot/2.0")).crawl()
    assert {r.user_agent for r in site.requests} == {"UnitTestBot/2.0"}


async def test_per_host_concurrency_limit_holds_under_load() -> None:
    routes = {"/robots.txt": Route(status=404)}
    routes["/"] = Route(body="".join(f'<a href="/p{i}">{i}</a>' for i in range(30)))
    for i in range(30):
        routes[f"/p{i}"] = Route(body="leaf", delay=0.02)
    async with DemoSite(routes) as site:
        report = await Crawler(config(site.url + "/", concurrency=20, per_host_concurrency=3)).crawl()
    assert report.fetched == 31
    assert site.peak_in_flight == 3


async def test_robots_crawl_delay_spaces_requests() -> None:
    routes = demo_routes(posts=1, crawl_delay=1)
    async with DemoSite(routes) as site:
        cfg = config(site.url + "/blog/post-1", max_depth=0, max_crawl_delay=0.15)
        await Crawler(cfg).crawl()
    starts = [r.started for r in site.requests]
    assert [r.path for r in site.requests] == ["/robots.txt", "/blog/post-1"]
    # Crawl-delay is read from robots.txt, then capped by max_crawl_delay.
    assert starts[1] - starts[0] >= 0.14


async def test_max_pages_is_a_hard_budget() -> None:
    async with DemoSite(demo_routes(posts=5)) as site:
        report = await Crawler(config(site.url + "/", max_pages=4, concurrency=8)).crawl()
    assert report.fetched == 4
    assert report.budget_exhausted
    assert len([r for r in site.requests if r.path != "/robots.txt"]) == 4


async def test_max_depth_limits_how_far_links_are_followed() -> None:
    async with DemoSite(demo_routes(posts=5)) as site:
        report = await Crawler(config(site.url + "/", max_depth=1)).crawl()
    assert max(p.depth for p in report.pages) == 1
    assert not any("/blog/post-" in p.url for p in report.pages)


async def test_ignoring_robots_is_possible_for_your_own_site() -> None:
    async with DemoSite(demo_routes(posts=1)) as site:
        report = await Crawler(config(site.url + "/", respect_robots=False)).crawl()
    assert site.url + "/private/admin" in {p.url for p in report.pages}
    assert site.hits("/robots.txt") == 0


async def test_disallowed_start_url_yields_empty_report() -> None:
    routes = {"/robots.txt": Route(body="User-agent: *\nDisallow: /\n", content_type="text/plain")}
    async with DemoSite(routes) as site:
        report = await Crawler(config(site.url + "/")).crawl()
    assert report.fetched == 0
    assert report.blocked_by_robots == [site.url + "/"]


async def test_allowed_origins_extend_scope_to_a_second_site() -> None:
    async with DemoSite({"/": Route(body="b-home")}) as b:
        a_routes = {"/": Route(body=f'<a href="{b.url}/">to b</a>')}
        async with DemoSite(a_routes) as a:
            cfg = config(a.url + "/", allowed_origins=frozenset({a.url, b.url}))
            report = await Crawler(cfg).crawl()
    assert {p.url for p in report.pages} == {a.url + "/", b.url + "/"}
    assert a.hits("/robots.txt") == 1 and b.hits("/robots.txt") == 1


async def test_persistent_503_gives_up_after_max_retries() -> None:
    routes = {"/robots.txt": Route(status=404), "/": Route(body="x", fail_first=100)}
    async with DemoSite(routes) as site:
        report = await Crawler(config(site.url + "/", max_retries=2)).crawl()
    (page,) = report.pages
    assert page.status == 503 and page.attempts == 3 and not page.ok
    assert site.hits("/") == 3


async def test_redirect_loops_terminate() -> None:
    routes = {
        "/robots.txt": Route(status=404),
        "/a": Route(status=302, headers={"Location": "/b"}),
        "/b": Route(status=302, headers={"Location": "/a"}),
    }
    async with DemoSite(routes) as site:
        report = await Crawler(config(site.url + "/a")).crawl()
    assert sorted(p.url.removeprefix(site.url) for p in report.pages) == ["/a", "/b"]


# -- unit tests with a fake fetcher ------------------------------------------


class FakeFetcher:
    def __init__(self, pages: dict[str, Response | list[Response | Exception]]) -> None:
        self.pages = pages
        self.calls: list[str] = []

    async def fetch(self, url: str) -> Response:
        self.calls.append(url)
        await asyncio.sleep(0)
        item = self.pages.get(url)
        if item is None:
            return Response(url, 404, {}, b"")
        if isinstance(item, list):
            item = item.pop(0) if len(item) > 1 else item[0]
        if isinstance(item, Exception):
            raise item
        return item


def html(url: str, body: str, **headers: str) -> Response:
    return Response(url, 200, {"content-type": "text/html", **headers}, body.encode())


async def test_backoff_doubles_and_honours_retry_after() -> None:
    root = "http://site.test/"
    fetcher = FakeFetcher(
        {
            root: [
                FetchError("reset", retryable=True),
                Response(root, 429, {"retry-after": "7"}, b""),
                FetchError("reset", retryable=True),
                html(root, "ok"),
            ]
        }
    )
    sleeps: list[float] = []

    async def fake_sleep(seconds: float) -> None:
        sleeps.append(seconds)

    cfg = config(root, max_retries=3, retry_base_delay=1.0, max_retry_delay=5.0)
    report = await Crawler(cfg, fetcher=fetcher, sleep=fake_sleep).crawl()
    assert report.pages[0].status == 200 and report.pages[0].attempts == 4
    assert sleeps == [1.0, 5.0, 4.0]  # 1*2^0, Retry-After 7 capped to 5, 1*2^2


async def test_non_retryable_error_is_reported_once() -> None:
    root = "http://site.test/"
    fetcher = FakeFetcher({root: [FetchError("body too large", retryable=False)]})
    report = await Crawler(config(root), fetcher=fetcher).crawl()
    (page,) = report.pages
    assert page.status is None and page.error == "body too large" and page.attempts == 1
    assert fetcher.calls.count(root) == 1


async def test_a_bug_while_processing_one_page_does_not_stop_the_crawl() -> None:
    root = "http://site.test/"

    class Exploding(Response):
        def text(self) -> str:
            raise RuntimeError("boom")

    fetcher = FakeFetcher(
        {
            root: html(root, '<a href="/bad">bad</a><a href="/good">good</a>'),
            root + "bad": Exploding(root + "bad", 200, {"content-type": "text/html"}, b""),
            root + "good": html(root + "good", "fine"),
        }
    )
    report = await Crawler(config(root), fetcher=fetcher).crawl()
    by_url = {p.url: p for p in report.pages}
    assert "internal error" in (by_url[root + "bad"].error or "")
    assert by_url[root + "good"].ok


async def test_crawler_is_single_use() -> None:
    crawler = Crawler(config("http://site.test/"), fetcher=FakeFetcher({}))
    await crawler.crawl()
    with pytest.raises(RuntimeError, match="one crawl"):
        await crawler.crawl()


async def test_no_tasks_are_left_running_after_a_crawl() -> None:
    async with DemoSite(demo_routes(posts=2)) as site:
        before = asyncio.all_tasks()
        await Crawler(config(site.url + "/", concurrency=10)).crawl()
        leftover = {t for t in asyncio.all_tasks() - before if not t.done()}
    assert {t.get_name() for t in leftover if t.get_name().startswith("crawler-worker")} == set()
