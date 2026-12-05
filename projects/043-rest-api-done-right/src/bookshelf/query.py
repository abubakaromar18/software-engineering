"""Filtering, sorting and keyset (cursor) pagination over book records.

Why keyset pagination instead of ``?offset=``: an offset shifts when rows are
inserted or deleted between requests, so clients see duplicates or miss
items. A keyset cursor says "continue after the item whose sort key was X",
which stays correct while the collection changes, and maps onto an indexed
``WHERE (k1, k2, id) > (...)`` query in a real database.

Cursors are opaque to clients (base64url JSON) and carry a fingerprint of
the filter + sort they were issued for, so reusing one with different query
parameters is rejected instead of silently returning a wrong page.
"""

from __future__ import annotations

import base64
import binascii
import hashlib
import json
from dataclasses import dataclass, field
from functools import total_ordering
from typing import Any, Callable, Iterable, Sequence

from .exceptions import InvalidQuery
from .models import Genre
from .repository import BookRecord

# Each sortable field maps to a function producing a JSON-friendly, totally
# ordered key. Titles and authors sort case-insensitively.
_SORT_FIELDS: dict[str, Callable[[BookRecord], Any]] = {
    "title": lambda r: r.fields.title.casefold(),
    "author": lambda r: r.fields.author.casefold(),
    "year": lambda r: r.fields.year,
    "created_at": lambda r: r.created_at.isoformat(),
}
SORTABLE_FIELDS = tuple(_SORT_FIELDS)
DEFAULT_SORT = "created_at"


@dataclass(frozen=True)
class SortKey:
    field: str
    descending: bool = False

    def __str__(self) -> str:
        return f"-{self.field}" if self.descending else self.field


def parse_sort(raw: str | None) -> tuple[SortKey, ...]:
    """Parse ``sort=-year,title`` into sort keys. A leading '-' means descending."""
    spec = (raw or DEFAULT_SORT).strip()
    keys: list[SortKey] = []
    seen: set[str] = set()
    for part in spec.split(","):
        part = part.strip()
        descending = part.startswith("-")
        name = part.lstrip("-+")
        if name not in _SORT_FIELDS:
            raise InvalidQuery(
                f"Cannot sort by '{name}'. Sortable fields: {', '.join(SORTABLE_FIELDS)}."
            )
        if name in seen:
            raise InvalidQuery(f"Sort field '{name}' is listed more than once.")
        seen.add(name)
        keys.append(SortKey(name, descending))
    return tuple(keys)


@dataclass(frozen=True)
class BookFilter:
    """Conjunctive filter: a record must satisfy every supplied criterion."""

    author: str | None = None
    genre: Genre | None = None
    year_min: int | None = None
    year_max: int | None = None
    tags: tuple[str, ...] = field(default_factory=tuple)
    q: str | None = None

    def __post_init__(self) -> None:
        if self.year_min is not None and self.year_max is not None and self.year_min > self.year_max:
            raise InvalidQuery("year_min must be less than or equal to year_max.")
        # Normalise so equivalent filters produce identical fingerprints.
        object.__setattr__(self, "tags", tuple(sorted({t.strip().lower() for t in self.tags})))

    def matches(self, record: BookRecord) -> bool:
        f = record.fields
        if self.author is not None and f.author.casefold() != self.author.casefold():
            return False
        if self.genre is not None and f.genre != self.genre:
            return False
        if self.year_min is not None and f.year < self.year_min:
            return False
        if self.year_max is not None and f.year > self.year_max:
            return False
        if self.tags and not set(self.tags).issubset(f.tags):
            return False
        if self.q is not None and self.q.casefold() not in f.title.casefold():
            return False
        return True

    def as_dict(self) -> dict[str, Any]:
        return {
            "author": self.author.casefold() if self.author else None,
            "genre": self.genre.value if self.genre else None,
            "year_min": self.year_min,
            "year_max": self.year_max,
            "tags": list(self.tags),
            "q": self.q.casefold() if self.q else None,
        }


@total_ordering
class _Desc:
    """Wrapper that inverts ordering so mixed asc/desc keys compare as one tuple."""

    __slots__ = ("value",)

    def __init__(self, value: Any) -> None:
        self.value = value

    def __eq__(self, other: object) -> bool:
        return isinstance(other, _Desc) and self.value == other.value

    def __lt__(self, other: "_Desc") -> bool:
        return other.value < self.value

    def __hash__(self) -> int:
        return hash(self.value)


def _raw_key(record: BookRecord, sort: Sequence[SortKey]) -> list[Any]:
    """Sort-key values plus the id as a unique tie-breaker (always ascending)."""
    return [_SORT_FIELDS[k.field](record) for k in sort] + [record.id]


def _comparable(raw: Sequence[Any], sort: Sequence[SortKey]) -> tuple[Any, ...]:
    parts = [_Desc(v) if k.descending else v for k, v in zip(sort, raw)]
    return tuple(parts) + (raw[-1],)


def _fingerprint(flt: BookFilter, sort: Sequence[SortKey]) -> str:
    material = json.dumps({"f": flt.as_dict(), "s": [str(k) for k in sort]}, sort_keys=True)
    return hashlib.sha256(material.encode()).hexdigest()[:16]


def encode_cursor(key: Sequence[Any], fingerprint: str) -> str:
    payload = json.dumps({"k": list(key), "fp": fingerprint}, separators=(",", ":"))
    return base64.urlsafe_b64encode(payload.encode()).decode().rstrip("=")


def decode_cursor(cursor: str, sort: Sequence[SortKey], fingerprint: str) -> tuple[Any, ...]:
    try:
        padded = cursor + "=" * (-len(cursor) % 4)
        payload = json.loads(base64.urlsafe_b64decode(padded.encode()))
        key = payload["k"]
        issued_for = payload["fp"]
    except (binascii.Error, ValueError, KeyError, TypeError, UnicodeDecodeError):
        raise InvalidQuery("The cursor is malformed.") from None
    if issued_for != fingerprint:
        raise InvalidQuery(
            "The cursor was issued for a different filter or sort; restart from the first page."
        )
    if not isinstance(key, list) or len(key) != len(sort) + 1:
        raise InvalidQuery("The cursor is malformed.")
    return _comparable(key, sort)


@dataclass(frozen=True)
class Page:
    items: list[BookRecord]
    next_cursor: str | None


def paginate(
    records: Iterable[BookRecord],
    flt: BookFilter,
    sort: Sequence[SortKey],
    *,
    limit: int,
    cursor: str | None = None,
) -> Page:
    """Filter, sort and return one page that starts strictly after ``cursor``."""
    fingerprint = _fingerprint(flt, sort)
    after = decode_cursor(cursor, sort, fingerprint) if cursor else None

    keyed = [(_comparable(_raw_key(r, sort), sort), r) for r in records if flt.matches(r)]
    if after is not None:
        try:
            keyed = [(k, r) for k, r in keyed if k > after]
        except TypeError:
            # Cursor values of the wrong type (e.g. a hand-edited cursor).
            raise InvalidQuery("The cursor is malformed.") from None
    keyed.sort(key=lambda pair: pair[0])

    window = [r for _, r in keyed[: limit + 1]]
    has_more = len(window) > limit
    items = window[:limit]
    next_cursor = encode_cursor(_raw_key(items[-1], sort), fingerprint) if has_more else None
    return Page(items=items, next_cursor=next_cursor)
