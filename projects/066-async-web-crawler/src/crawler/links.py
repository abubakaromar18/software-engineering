"""Link extraction from HTML using the standard library's tolerant parser.

Extraction is a pure function of (document, page URL): no I/O, so it is
tested without any server and can run in a thread pool if parsing ever
becomes the bottleneck.
"""

from __future__ import annotations

from dataclasses import dataclass
from html.parser import HTMLParser

from .urls import normalize


@dataclass(frozen=True, slots=True)
class ExtractedLinks:
    links: tuple[str, ...]
    """Normalized, de-duplicated absolute URLs in document order."""
    nofollow: bool
    """True when ``<meta name="robots" content="nofollow">`` asks crawlers not to follow any link."""
    noindex: bool


class _LinkParser(HTMLParser):
    def __init__(self) -> None:
        super().__init__(convert_charrefs=True)
        self.base_href: str | None = None
        self.hrefs: list[str] = []
        self.meta_directives: set[str] = set()

    def handle_starttag(self, tag: str, attrs: list[tuple[str, str | None]]) -> None:
        attributes = {name: value or "" for name, value in attrs}
        if tag == "base" and self.base_href is None and attributes.get("href"):
            # Only the first <base> counts, as in browsers.
            self.base_href = attributes["href"]
        elif tag in ("a", "area"):
            rel = attributes.get("rel", "").lower().split()
            if "href" in attributes and "nofollow" not in rel:
                self.hrefs.append(attributes["href"])
        elif tag == "meta" and attributes.get("name", "").lower() == "robots":
            content = attributes.get("content", "").lower()
            self.meta_directives.update(part.strip() for part in content.split(","))


def extract_links(html: str, page_url: str) -> ExtractedLinks:
    """Return the crawlable links of ``html``, resolved against ``page_url`` (or its ``<base>``)."""
    parser = _LinkParser()
    parser.feed(html)
    parser.close()

    base = page_url
    if parser.base_href:
        base = normalize(parser.base_href, page_url) or page_url

    directives = parser.meta_directives
    nofollow = "nofollow" in directives or "none" in directives
    noindex = "noindex" in directives or "none" in directives

    seen: dict[str, None] = {}  # insertion-ordered set
    if not nofollow:
        for href in parser.hrefs:
            url = normalize(href, base)
            if url is not None:
                seen.setdefault(url, None)
    return ExtractedLinks(links=tuple(seen), nofollow=nofollow, noindex=noindex)
