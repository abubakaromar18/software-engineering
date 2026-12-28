import asyncio

from crawler.http import FetchError, Response
from crawler.robots import RobotsCache

UA = "TestBot"


def responder(*responses: Response | Exception):
    """A fetch function that returns the given responses in order and counts calls."""
    queue = list(responses)
    calls: list[str] = []

    async def fetch(url: str) -> Response:
        calls.append(url)
        await asyncio.sleep(0.01)  # give concurrent callers a chance to pile up
        item = queue.pop(0)
        if isinstance(item, Exception):
            raise item
        return item

    return fetch, calls


def ok(text: str) -> Response:
    return Response("r", 200, {"content-type": "text/plain"}, text.encode())


async def test_rules_and_crawl_delay_are_applied() -> None:
    fetch, _ = responder(ok("User-agent: *\nDisallow: /private/\nCrawl-delay: 2\n\nUser-agent: BadBot\nDisallow: /\n"))
    policy = await RobotsCache(fetch).policy_for("http://site.test/anything")
    assert policy.can_fetch(UA, "http://site.test/blog/")
    assert not policy.can_fetch(UA, "http://site.test/private/x")
    assert not policy.can_fetch("BadBot", "http://site.test/blog/")
    assert policy.crawl_delay(UA) == 2.0
    assert policy.source == "robots.txt"


async def test_concurrent_lookups_for_one_origin_fetch_once() -> None:
    fetch, calls = responder(ok("User-agent: *\nDisallow:\n"))
    cache = RobotsCache(fetch)
    policies = await asyncio.gather(*(cache.policy_for(f"http://site.test/p{i}") for i in range(50)))
    assert calls == ["http://site.test/robots.txt"]
    assert len({id(p) for p in policies}) == 1


async def test_each_origin_has_its_own_policy() -> None:
    fetch, calls = responder(ok("User-agent: *\nDisallow: /\n"), ok(""))
    cache = RobotsCache(fetch)
    a = await cache.policy_for("http://a.test/x")
    b = await cache.policy_for("http://b.test:8080/x")
    assert calls == ["http://a.test/robots.txt", "http://b.test:8080/robots.txt"]
    assert not a.can_fetch(UA, "http://a.test/x")
    assert b.can_fetch(UA, "http://b.test:8080/x")


async def test_missing_robots_allows_everything() -> None:
    fetch, _ = responder(Response("r", 404, {}, b""))
    policy = await RobotsCache(fetch).policy_for("http://site.test/")
    assert policy.can_fetch(UA, "http://site.test/private/x")


async def test_server_error_disallows_everything() -> None:
    fetch, _ = responder(Response("r", 503, {}, b""))
    policy = await RobotsCache(fetch).policy_for("http://site.test/")
    assert not policy.can_fetch(UA, "http://site.test/")


async def test_network_error_disallows_everything() -> None:
    fetch, _ = responder(FetchError("down", retryable=True))
    policy = await RobotsCache(fetch).policy_for("http://site.test/")
    assert not policy.can_fetch(UA, "http://site.test/")
    assert "unreachable" in policy.source


async def test_redirects_are_followed() -> None:
    fetch, calls = responder(
        Response("r", 301, {"location": "/new-robots.txt"}, b""),
        ok("User-agent: *\nDisallow: /x\n"),
    )
    policy = await RobotsCache(fetch).policy_for("http://site.test/")
    assert calls[-1] == "http://site.test/new-robots.txt"
    assert not policy.can_fetch(UA, "http://site.test/x")


async def test_cancelling_one_waiter_does_not_cancel_the_shared_load() -> None:
    fetch, calls = responder(ok("User-agent: *\nDisallow: /x\n"))
    cache = RobotsCache(fetch)
    first = asyncio.create_task(cache.policy_for("http://site.test/a"))
    await asyncio.sleep(0)
    first.cancel()
    policy = await cache.policy_for("http://site.test/b")
    assert not policy.can_fetch(UA, "http://site.test/x")
    assert len(calls) == 1
