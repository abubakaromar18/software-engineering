"""A tiny local HTTP server that plays "the website" for tests and demos.

It is the crawler's test double for the whole internet: routes are data,
behaviour such as latency, transient 503s, redirects and chunked bodies is
configured per route, and the server records every request it receives so
tests can assert *politeness*, which the crawler's own output cannot show:
peak concurrency, request spacing, the User-Agent sent, and how often each
path was hit.

It binds to 127.0.0.1 by default and answers only what its routes define.
"""

from __future__ import annotations

import asyncio
import contextlib
import time
from dataclasses import dataclass, field
from types import TracebackType
from urllib.parse import urlsplit


@dataclass
class Route:
    status: int = 200
    body: str = ""
    content_type: str = "text/html; charset=utf-8"
    headers: dict[str, str] = field(default_factory=dict)
    delay: float = 0.0
    """Seconds to wait before answering (simulated server latency)."""
    chunked: bool = False
    fail_first: int = 0
    """Answer ``503 Service Unavailable`` to the first N requests, then normally."""


@dataclass(frozen=True, slots=True)
class RequestRecord:
    path: str
    user_agent: str
    started: float


class DemoSite:
    def __init__(self, routes: dict[str, Route], *, host: str = "127.0.0.1", port: int = 0) -> None:
        self.routes = routes
        self._host = host
        self._port = port
        self._server: asyncio.Server | None = None
        self.requests: list[RequestRecord] = []
        self.in_flight = 0
        self.peak_in_flight = 0

    # -- lifecycle ------------------------------------------------------------

    async def start(self) -> None:
        self._server = await asyncio.start_server(self._handle, self._host, self._port)
        self._port = self._server.sockets[0].getsockname()[1]

    async def stop(self) -> None:
        if self._server is not None:
            self._server.close()
            await self._server.wait_closed()
            self._server = None

    async def __aenter__(self) -> DemoSite:
        await self.start()
        return self

    async def __aexit__(
        self, exc_type: type[BaseException] | None, exc: BaseException | None, tb: TracebackType | None
    ) -> None:
        await self.stop()

    @property
    def url(self) -> str:
        return f"http://{self._host}:{self._port}"

    def hits(self, path: str) -> int:
        return sum(1 for r in self.requests if r.path == path)

    # -- request handling -----------------------------------------------------

    async def _handle(self, reader: asyncio.StreamReader, writer: asyncio.StreamWriter) -> None:
        self.in_flight += 1
        self.peak_in_flight = max(self.peak_in_flight, self.in_flight)
        try:
            head = await asyncio.wait_for(reader.readuntil(b"\r\n\r\n"), timeout=5)
            request_line, *header_lines = head.decode("iso-8859-1").split("\r\n")
            _method, target, _version = request_line.split(" ", 2)
            headers = {
                name.strip().lower(): value.strip()
                for name, _, value in (line.partition(":") for line in header_lines if line)
            }
            path = urlsplit(target).path
            self.requests.append(RequestRecord(path, headers.get("user-agent", ""), time.monotonic()))
            await self._respond(writer, path)
        except (asyncio.IncompleteReadError, asyncio.LimitOverrunError, TimeoutError, ValueError, OSError):
            pass  # malformed or abandoned request: just drop the connection
        finally:
            self.in_flight -= 1
            writer.close()
            with contextlib.suppress(OSError):
                await writer.wait_closed()

    async def _respond(self, writer: asyncio.StreamWriter, path: str) -> None:
        route = self.routes.get(path)
        if route is None:
            route = Route(status=404, body="<h1>Not found</h1>")
        if route.delay:
            await asyncio.sleep(route.delay)
        if route.fail_first and self.hits(path) <= route.fail_first:
            route = Route(status=503, body="try again", content_type="text/plain", headers={"Retry-After": "0"})

        body = route.body.encode("utf-8")
        headers = {"Content-Type": route.content_type, "Connection": "close", **route.headers}
        if route.chunked:
            headers["Transfer-Encoding"] = "chunked"
        else:
            headers["Content-Length"] = str(len(body))
        head = f"HTTP/1.1 {route.status} {_REASONS.get(route.status, 'Status')}\r\n"
        head += "".join(f"{k}: {v}\r\n" for k, v in headers.items()) + "\r\n"
        writer.write(head.encode("iso-8859-1"))
        if route.chunked:
            for i in range(0, len(body), 16):
                piece = body[i : i + 16]
                writer.write(f"{len(piece):x}\r\n".encode() + piece + b"\r\n")
            writer.write(b"0\r\n\r\n")
        else:
            writer.write(body)
        await writer.drain()


_REASONS = {
    200: "OK",
    301: "Moved Permanently",
    302: "Found",
    404: "Not Found",
    500: "Internal Server Error",
    503: "Service Unavailable",
}


def _page(title: str, *links: str, extra_head: str = "") -> str:
    items = "\n".join(f"    <li>{link}</li>" for link in links)
    return (
        f"<!doctype html>\n<html><head><title>{title}</title>{extra_head}</head>\n"
        f"<body><h1>{title}</h1>\n<ul>\n{items}\n</ul></body></html>\n"
    )


def demo_routes(*, posts: int = 5, crawl_delay: int | None = None) -> dict[str, Route]:
    """A small blog that exercises every crawler behaviour worth showing.

    * relative, absolute, ``..`` and fragment links that normalize to the same pages;
    * a ``/private/`` section disallowed by robots.txt;
    * a 301 redirect, a 404, a page that fails twice with 503 before succeeding;
    * a chunked response, a plain-text file, a ``rel=nofollow`` link,
      a page with ``<meta name=robots content=nofollow>``, and external links.
    """
    robots = "User-agent: *\nDisallow: /private/\n"
    if crawl_delay is not None:
        robots += f"Crawl-delay: {crawl_delay}\n"

    post_links = [f'<a href="post-{i}">Post {i}</a>' for i in range(1, posts + 1)]
    routes: dict[str, Route] = {
        "/robots.txt": Route(body=robots, content_type="text/plain"),
        "/": Route(
            body=_page(
                "Home",
                '<a href="/about">About</a>',
                '<a href="/blog/">Blog</a>',
                '<a href="/old-about">Old about link (redirects)</a>',
                '<a href="/private/admin">Admin (robots-disallowed)</a>',
                '<a href="/missing">Broken link</a>',
                '<a href="/flaky">Flaky page</a>',
                '<a href="/chunked">Chunked page</a>',
                '<a href="/feed.txt">Plain-text feed</a>',
                '<a href="/login" rel="nofollow">Login (nofollow)</a>',
                '<a href="http://example.invalid/">External site</a>',
                '<a href="mailto:hello@example.invalid">Email</a>',
                '<a href="#top">Fragment only</a>',
            )
        ),
        "/about": Route(body=_page("About", '<a href="/">Home</a>', '<a href="./blog/../about#team">Self</a>')),
        "/old-about": Route(status=301, headers={"Location": "/about"}),
        "/blog/": Route(body=_page("Blog", *post_links, '<a href="../">Home</a>')),
        "/private/admin": Route(body=_page("Secret admin")),
        "/flaky": Route(body=_page("Flaky but fine", '<a href="/">Home</a>'), fail_first=2),
        "/chunked": Route(body=_page("Chunked", '<a href="/blog/post-1">Post 1</a>'), chunked=True),
        "/feed.txt": Route(body="not html, so not parsed for links: /never-crawled\n", content_type="text/plain"),
        "/login": Route(body=_page("Login")),
        # Reachable only from post 2, and it asks crawlers not to follow its links.
        "/archive": Route(
            body=_page(
                "Archive",
                '<a href="/never-linked">Hidden</a>',
                extra_head='<meta name="robots" content="noindex, nofollow">',
            )
        ),
        "/never-linked": Route(body=_page("You should not see this in a crawl")),
    }
    for i in range(1, posts + 1):
        links = ['<a href="/blog/">Back to blog</a>']
        if i < posts:
            links.append(f'<a href="post-{i + 1}">Next post</a>')
        if i == 2:
            links.append('<a href="/archive">Archive</a>')
        routes[f"/blog/post-{i}"] = Route(body=_page(f"Post {i}", *links))
    return routes
