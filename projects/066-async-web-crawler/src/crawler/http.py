"""A deliberately small HTTP/1.1 client built on ``asyncio`` streams.

It speaks just enough HTTP for crawling a local site: ``GET`` with
``Connection: close``, ``Content-Length``, chunked and read-to-EOF bodies, and
a hard cap on body size. Redirects are *returned*, not followed, so the
crawler can apply its scope, robots and dedup rules to every hop.

Plain ``http`` only: the crawler is meant for localhost test sites, and
leaving TLS out keeps the client small enough to read in one sitting.
Anything that implements :class:`Fetcher` (for example an ``aiohttp``
adapter) can be swapped in without touching the crawler.
"""

from __future__ import annotations

import asyncio
import contextlib
from dataclasses import dataclass
from typing import Protocol
from urllib.parse import urlsplit

_MAX_HEADER_BYTES = 64 * 1024


class FetchError(Exception):
    """A request that produced no usable HTTP response."""

    def __init__(self, message: str, *, retryable: bool) -> None:
        super().__init__(message)
        self.retryable = retryable


@dataclass(frozen=True, slots=True)
class Response:
    url: str
    status: int
    headers: dict[str, str]
    """Header names are lowercased; repeated headers are joined with ``", "``."""
    body: bytes

    @property
    def content_type(self) -> str:
        return self.headers.get("content-type", "").split(";")[0].strip().lower()

    @property
    def is_redirect(self) -> bool:
        return self.status in (301, 302, 303, 307, 308) and "location" in self.headers

    def text(self) -> str:
        charset = "utf-8"
        for param in self.headers.get("content-type", "").split(";")[1:]:
            key, _, value = param.strip().partition("=")
            if key.lower() == "charset" and value:
                charset = value.strip('"')
        try:
            return self.body.decode(charset, errors="replace")
        except LookupError:  # unknown charset name
            return self.body.decode("utf-8", errors="replace")


class Fetcher(Protocol):
    """Anything that can turn a URL into a :class:`Response` or raise :class:`FetchError`."""

    async def fetch(self, url: str) -> Response: ...


class HttpFetcher:
    """Opens one connection per request; see the module docstring for scope."""

    def __init__(self, *, user_agent: str, timeout: float, max_body_bytes: int) -> None:
        self._user_agent = user_agent
        self._timeout = timeout
        self._max_body_bytes = max_body_bytes

    async def fetch(self, url: str) -> Response:
        parts = urlsplit(url)
        if parts.scheme != "http" or not parts.hostname:
            raise FetchError(f"unsupported URL (plain http only): {url}", retryable=False)
        try:
            async with asyncio.timeout(self._timeout):
                return await self._fetch(url, parts.hostname, parts.port or 80)
        except TimeoutError as exc:
            raise FetchError(f"timed out after {self._timeout}s", retryable=True) from exc
        except (OSError, asyncio.IncompleteReadError) as exc:
            raise FetchError(f"connection error: {exc!r}", retryable=True) from exc

    async def _fetch(self, url: str, host: str, port: int) -> Response:
        split = urlsplit(url)
        target = (split.path or "/") + (f"?{split.query}" if split.query else "")
        reader, writer = await asyncio.open_connection(host, port, limit=_MAX_HEADER_BYTES)
        try:
            request = (
                f"GET {target} HTTP/1.1\r\n"
                f"Host: {split.netloc}\r\n"
                f"User-Agent: {self._user_agent}\r\n"
                "Accept: text/html, text/plain;q=0.9, */*;q=0.1\r\n"
                "Accept-Encoding: identity\r\n"
                "Connection: close\r\n\r\n"
            )
            writer.write(request.encode("ascii"))
            await writer.drain()
            status, headers = await self._read_head(reader)
            body = await self._read_body(reader, headers, status)
            return Response(url=url, status=status, headers=headers, body=body)
        finally:
            writer.close()
            with contextlib.suppress(OSError):
                await writer.wait_closed()

    @staticmethod
    async def _read_head(reader: asyncio.StreamReader) -> tuple[int, dict[str, str]]:
        try:
            raw = await reader.readuntil(b"\r\n\r\n")
        except asyncio.LimitOverrunError as exc:
            raise FetchError("response headers too large", retryable=False) from exc
        lines = raw.decode("iso-8859-1").split("\r\n")
        status_line = lines[0].split(" ", 2)
        if len(status_line) < 2 or not status_line[0].startswith("HTTP/") or not status_line[1].isdigit():
            raise FetchError(f"malformed status line: {lines[0]!r}", retryable=False)
        headers: dict[str, str] = {}
        for line in lines[1:]:
            if not line:
                continue
            name, sep, value = line.partition(":")
            if not sep:
                raise FetchError(f"malformed header line: {line!r}", retryable=False)
            key = name.strip().lower()
            value = value.strip()
            headers[key] = f"{headers[key]}, {value}" if key in headers else value
        return int(status_line[1]), headers

    async def _read_body(self, reader: asyncio.StreamReader, headers: dict[str, str], status: int) -> bytes:
        if status in (204, 304) or 100 <= status < 200:
            return b""
        if "chunked" in headers.get("transfer-encoding", "").lower():
            return await self._read_chunked(reader)
        if "content-length" in headers:
            try:
                length = int(headers["content-length"])
            except ValueError as exc:
                raise FetchError("invalid Content-Length", retryable=False) from exc
            self._check_size(length)
            return await reader.readexactly(length)
        # No framing: the body runs until the server closes the connection.
        body = bytearray()
        while chunk := await reader.read(64 * 1024):
            body += chunk
            self._check_size(len(body))
        return bytes(body)

    async def _read_chunked(self, reader: asyncio.StreamReader) -> bytes:
        body = bytearray()
        while True:
            size_line = await reader.readuntil(b"\r\n")
            try:
                size = int(size_line.split(b";", 1)[0].strip(), 16)
            except ValueError as exc:
                raise FetchError(f"invalid chunk size: {size_line!r}", retryable=False) from exc
            if size == 0:
                # Skip optional trailer headers up to the terminating blank line.
                while (await reader.readuntil(b"\r\n")) != b"\r\n":
                    pass
                return bytes(body)
            self._check_size(len(body) + size)
            body += await reader.readexactly(size)
            await reader.readexactly(2)  # CRLF after each chunk

    def _check_size(self, size: int) -> None:
        if size > self._max_body_bytes:
            raise FetchError(f"body exceeds {self._max_body_bytes} bytes", retryable=False)
