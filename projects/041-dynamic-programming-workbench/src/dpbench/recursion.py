"""Helpers for running deeply recursive (memoized) solvers safely.

Top-down solutions recurse once per sub-problem along a dependency chain, so
their stack depth grows with input size. CPython's default limit (1000) is too
small for realistic benchmark inputs, so memoized solvers raise it temporarily
and restore it afterwards rather than mutating global state for good.
"""

from __future__ import annotations

import sys
from contextlib import contextmanager
from typing import Iterator

# Each logical DP frame costs a few interpreter frames (the solver plus the
# lru_cache wrapper), so we pad the requested depth generously.
_FRAMES_PER_LEVEL = 4
_BASE_HEADROOM = 200


@contextmanager
def recursion_depth(levels: int) -> Iterator[None]:
    """Ensure at least ``levels`` logical recursion levels are available."""
    if levels < 0:
        raise ValueError("levels must be non-negative")
    previous = sys.getrecursionlimit()
    needed = levels * _FRAMES_PER_LEVEL + _BASE_HEADROOM
    if needed > previous:
        sys.setrecursionlimit(needed)
    try:
        yield
    finally:
        sys.setrecursionlimit(previous)
