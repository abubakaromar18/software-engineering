"""Entity tags and conditional-request matching (RFC 9110 §8.8.3, §13.1).

ETags here are *content hashes* of the JSON representation, so any change a
client could observe produces a new tag and identical content always yields
the same tag, independently of how the server stores versions.
"""

from __future__ import annotations

import hashlib
import json
import re
from typing import Any

_ETAG_RE = re.compile(r'(W/)?"([^"]*)"')


def compute_etag(representation: Any, *, weak: bool = False) -> str:
    """Return a quoted entity tag for a JSON-serialisable representation."""
    canonical = json.dumps(representation, sort_keys=True, separators=(",", ":"), default=str)
    digest = hashlib.sha256(canonical.encode("utf-8")).hexdigest()[:32]
    tag = f'"{digest}"'
    return f"W/{tag}" if weak else tag


def _parse(header: str) -> list[tuple[bool, str]]:
    """Parse a comma-separated entity-tag list into (is_weak, opaque) pairs."""
    return [(bool(m.group(1)), m.group(2)) for m in _ETAG_RE.finditer(header)]


def _opaque(etag: str) -> tuple[bool, str]:
    parsed = _parse(etag)
    if len(parsed) != 1:
        raise ValueError(f"not a single entity tag: {etag!r}")
    return parsed[0]


def if_match_satisfied(header: str, current: str) -> bool:
    """If-Match uses *strong* comparison: weak tags never match."""
    if header.strip() == "*":
        return True
    current_weak, current_opaque = _opaque(current)
    if current_weak:
        return False
    return any(not weak and opaque == current_opaque for weak, opaque in _parse(header))


def if_none_match_satisfied(header: str, current: str) -> bool:
    """Return True when the client's cached copy is still current (=> 304).

    If-None-Match uses *weak* comparison: W/"x" and "x" are equivalent.
    """
    if header.strip() == "*":
        return True
    _, current_opaque = _opaque(current)
    return any(opaque == current_opaque for _, opaque in _parse(header))
