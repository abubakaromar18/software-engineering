"""Crawl results: plain data, separate from the engine so they can be rendered or serialized freely."""

from __future__ import annotations

from dataclasses import asdict, dataclass, field
from typing import Any


@dataclass(frozen=True, slots=True)
class PageResult:
    url: str
    depth: int
    status: int | None
    """HTTP status, or ``None`` when no response was received (see ``error``)."""
    attempts: int
    elapsed: float
    content_type: str = ""
    links_found: int = 0
    redirect_to: str | None = None
    error: str | None = None

    @property
    def ok(self) -> bool:
        return self.status is not None and 200 <= self.status < 400


@dataclass(slots=True)
class CrawlReport:
    start_url: str
    pages: list[PageResult] = field(default_factory=list)
    blocked_by_robots: list[str] = field(default_factory=list)
    out_of_scope: int = 0
    """Links seen that point outside the allowed origins (counted, never fetched)."""
    budget_exhausted: bool = False
    duration: float = 0.0

    @property
    def fetched(self) -> int:
        return len(self.pages)

    @property
    def failed(self) -> list[PageResult]:
        return [p for p in self.pages if not p.ok]

    def status_counts(self) -> dict[str, int]:
        counts: dict[str, int] = {}
        for page in self.pages:
            key = str(page.status) if page.status is not None else "error"
            counts[key] = counts.get(key, 0) + 1
        return dict(sorted(counts.items()))

    def to_dict(self) -> dict[str, Any]:
        return {
            "start_url": self.start_url,
            "duration_seconds": round(self.duration, 3),
            "fetched": self.fetched,
            "status_counts": self.status_counts(),
            "blocked_by_robots": sorted(self.blocked_by_robots),
            "out_of_scope_links": self.out_of_scope,
            "budget_exhausted": self.budget_exhausted,
            "pages": [asdict(p) for p in sorted(self.pages, key=lambda p: p.url)],
        }

    def summary(self) -> str:
        lines = [
            f"Crawled {self.start_url} in {self.duration:.2f}s",
            f"  pages fetched      : {self.fetched}",
            f"  status codes       : {', '.join(f'{k} x{v}' for k, v in self.status_counts().items()) or '-'}",
            f"  blocked by robots  : {len(self.blocked_by_robots)}",
            f"  out-of-scope links : {self.out_of_scope}",
        ]
        if self.budget_exhausted:
            lines.append("  stopped early      : max_pages reached")
        lines.append("")
        for page in sorted(self.pages, key=lambda p: (p.depth, p.url)):
            status = page.status if page.status is not None else "ERR"
            lines.append(f"  [{status}] d={page.depth} {page.url}  ({_describe(page)})")
        return "\n".join(lines)


def _describe(page: PageResult) -> str:
    if page.error:
        detail = page.error
    elif page.redirect_to:
        detail = f"-> {page.redirect_to}"
    elif page.status is not None and page.status >= 400:
        detail = "broken"
    elif page.content_type in ("text/html", "application/xhtml+xml"):
        detail = f"{page.links_found} link{'' if page.links_found == 1 else 's'}"
    else:
        detail = page.content_type or "no content type"
    if page.attempts > 1:
        detail += f", {page.attempts} attempts"
    return detail
