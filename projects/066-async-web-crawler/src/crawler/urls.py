"""URL normalization and scoping.

Deduplication is only as good as normalization: ``http://Host:80/a/../b#top``
and ``http://host/b`` are the same page and must produce the same key, or the
crawler fetches it twice.
"""

from __future__ import annotations

from urllib.parse import urljoin, urlsplit, urlunsplit

SUPPORTED_SCHEMES = frozenset({"http", "https"})
_DEFAULT_PORTS = {"http": 80, "https": 443}


def normalize(url: str, base: str | None = None) -> str | None:
    """Return the canonical absolute form of ``url``, or ``None`` if it is not crawlable.

    Applied rules: resolve against ``base``; lowercase scheme and host; drop
    the default port, user info and fragment; empty path becomes ``/``; dot
    segments are removed. The query string is kept verbatim because servers
    may treat parameter order as significant.
    """
    url = url.strip()
    if not url:
        return None
    if base is not None:
        url = urljoin(base, url)
    try:
        parts = urlsplit(url)
        port = parts.port
    except ValueError:  # e.g. a non-numeric port
        return None
    scheme = parts.scheme.lower()
    host = parts.hostname
    if scheme not in SUPPORTED_SCHEMES or not host:
        return None

    netloc = f"[{host}]" if ":" in host else host
    if port is not None and port != _DEFAULT_PORTS[scheme]:
        netloc = f"{netloc}:{port}"
    path = remove_dot_segments(parts.path) or "/"
    return urlunsplit((scheme, netloc, path, parts.query, ""))


def remove_dot_segments(path: str) -> str:
    """Resolve ``.`` and ``..`` segments (RFC 3986 section 5.2.4), keeping a trailing slash."""
    if not path:
        return path
    output: list[str] = []
    segments = path.split("/")
    for i, segment in enumerate(segments):
        last = i == len(segments) - 1
        if segment == ".":
            if last:
                output.append("")
        elif segment == "..":
            if len(output) > 1:
                output.pop()
            if last:
                output.append("")
        else:
            output.append(segment)
    result = "/".join(output)
    if path.startswith("/") and not result.startswith("/"):
        result = "/" + result
    return result


def origin_of(url: str) -> str:
    """``scheme://host[:port]`` of an already-normalized URL."""
    parts = urlsplit(url)
    return f"{parts.scheme}://{parts.netloc}"


def host_key(url: str) -> str:
    """The key politeness limits are applied to: host plus port, so that two
    test servers on one machine are throttled independently."""
    return urlsplit(url).netloc
