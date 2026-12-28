import asyncio

import pytest

from crawler.demosite import DemoSite, Route
from crawler.http import FetchError, HttpFetcher, Response


def fetcher(timeout: float = 2.0, max_body_bytes: int = 10_000) -> HttpFetcher:
    return HttpFetcher(user_agent="TestBot/1.0", timeout=timeout, max_body_bytes=max_body_bytes)


async def test_fetches_content_length_body_and_sends_user_agent() -> None:
    async with DemoSite({"/": Route(body="<p>hello</p>")}) as site:
        response = await fetcher().fetch(site.url + "/")
    assert response.status == 200
    assert response.content_type == "text/html"
    assert response.text() == "<p>hello</p>"
    assert site.requests[0].user_agent == "TestBot/1.0"


async def test_decodes_chunked_body() -> None:
    body = "x" * 100 + "ü"
    async with DemoSite({"/c": Route(body=body, chunked=True)}) as site:
        response = await fetcher().fetch(site.url + "/c")
    assert response.headers["transfer-encoding"] == "chunked"
    assert response.text() == body


async def test_returns_redirects_instead_of_following_them() -> None:
    async with DemoSite({"/old": Route(status=301, headers={"Location": "/new"})}) as site:
        response = await fetcher().fetch(site.url + "/old")
    assert response.is_redirect
    assert response.headers["location"] == "/new"
    assert site.hits("/new") == 0


async def test_slow_server_raises_retryable_timeout() -> None:
    async with DemoSite({"/slow": Route(body="late", delay=1.0)}) as site:
        with pytest.raises(FetchError, match="timed out") as info:
            await fetcher(timeout=0.1).fetch(site.url + "/slow")
    assert info.value.retryable


async def test_connection_refused_is_retryable() -> None:
    site = DemoSite({})
    await site.start()
    url = site.url + "/"
    await site.stop()  # nothing listens on that port any more
    with pytest.raises(FetchError, match="connection error") as info:
        await fetcher().fetch(url)
    assert info.value.retryable


@pytest.mark.parametrize("chunked", [False, True])
async def test_oversized_body_is_rejected_not_buffered(chunked: bool) -> None:
    async with DemoSite({"/big": Route(body="y" * 5_000, chunked=chunked)}) as site:
        with pytest.raises(FetchError, match="exceeds") as info:
            await fetcher(max_body_bytes=1_000).fetch(site.url + "/big")
    assert not info.value.retryable


async def test_body_without_framing_is_read_until_close() -> None:
    async def handler(reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        await reader.readuntil(b"\r\n\r\n")
        writer.write(b"HTTP/1.0 200 OK\r\nContent-Type: text/plain\r\nSet-Cookie: a=1\r\nSet-Cookie: b=2\r\n\r\n")
        writer.write(b"until EOF")
        await writer.drain()
        writer.close()

    server = await asyncio.start_server(handler, "127.0.0.1", 0)
    port = server.sockets[0].getsockname()[1]
    async with server:
        response = await fetcher().fetch(f"http://127.0.0.1:{port}/")
    assert response.body == b"until EOF"
    assert response.headers["set-cookie"] == "a=1, b=2"


async def test_garbage_response_is_a_non_retryable_error() -> None:
    async def handler(reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        await reader.readuntil(b"\r\n\r\n")
        writer.write(b"SSH-2.0-OpenSSH\r\n\r\n")
        await writer.drain()
        writer.close()

    server = await asyncio.start_server(handler, "127.0.0.1", 0)
    port = server.sockets[0].getsockname()[1]
    async with server:
        with pytest.raises(FetchError, match="malformed status line") as info:
            await fetcher().fetch(f"http://127.0.0.1:{port}/")
    assert not info.value.retryable


async def test_https_is_refused_explicitly() -> None:
    with pytest.raises(FetchError, match="plain http only"):
        await fetcher().fetch("https://localhost/")


def test_response_charset_handling() -> None:
    latin = Response("u", 200, {"content-type": 'text/html; charset="iso-8859-1"'}, "café".encode("latin-1"))
    assert latin.text() == "café"
    unknown = Response("u", 200, {"content-type": "text/html; charset=bogus"}, b"ok")
    assert unknown.text() == "ok"
