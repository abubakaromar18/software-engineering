"""Levenshtein edit distance with an optional edit script.

Recurrence over prefixes ``a[:i]`` and ``b[:j]``::

    d(i, 0) = i,  d(0, j) = j
    d(i, j) = d(i-1, j-1)                                  if a[i-1] == b[j-1]
            = 1 + min(d(i-1, j), d(i, j-1), d(i-1, j-1))   otherwise
"""

from __future__ import annotations

from dataclasses import dataclass
from enum import Enum
from functools import lru_cache

from dpbench.recursion import recursion_depth


class Op(str, Enum):
    KEEP = "keep"
    SUBSTITUTE = "substitute"
    INSERT = "insert"
    DELETE = "delete"


@dataclass(frozen=True)
class Edit:
    op: Op
    source: str  # character from ``a`` ("" for inserts)
    target: str  # character from ``b`` ("" for deletes)


@dataclass(frozen=True)
class EditResult:
    distance: int
    # Ordered edit script turning ``a`` into ``b``; ``None`` for the
    # two-row solver, which discards the table needed to rebuild it.
    script: tuple[Edit, ...] | None


def apply_script(a: str, script: tuple[Edit, ...]) -> str:
    """Replay an edit script against ``a``; used to verify scripts in tests."""
    out: list[str] = []
    pos = 0
    for edit in script:
        if edit.op is Op.INSERT:
            out.append(edit.target)
            continue
        if pos >= len(a) or a[pos] != edit.source:
            raise ValueError(f"script does not match source at position {pos}")
        if edit.op is Op.KEEP:
            out.append(edit.source)
        elif edit.op is Op.SUBSTITUTE:
            out.append(edit.target)
        pos += 1  # DELETE consumes a source char and emits nothing
    if pos != len(a):
        raise ValueError("script did not consume the whole source string")
    return "".join(out)


def _trace(a: str, b: str, dist) -> tuple[Edit, ...]:
    """Walk back from (len(a), len(b)) using any ``dist(i, j)`` accessor."""
    i, j = len(a), len(b)
    script: list[Edit] = []
    while i > 0 or j > 0:
        if i > 0 and j > 0 and a[i - 1] == b[j - 1] and dist(i, j) == dist(i - 1, j - 1):
            script.append(Edit(Op.KEEP, a[i - 1], b[j - 1]))
            i, j = i - 1, j - 1
        elif i > 0 and j > 0 and dist(i, j) == dist(i - 1, j - 1) + 1:
            script.append(Edit(Op.SUBSTITUTE, a[i - 1], b[j - 1]))
            i, j = i - 1, j - 1
        elif i > 0 and dist(i, j) == dist(i - 1, j) + 1:
            script.append(Edit(Op.DELETE, a[i - 1], ""))
            i -= 1
        else:
            script.append(Edit(Op.INSERT, "", b[j - 1]))
            j -= 1
    return tuple(reversed(script))


def memoized(a: str, b: str) -> EditResult:
    """Top-down; matching characters skip straight to the diagonal sub-problem."""

    @lru_cache(maxsize=None)
    def d(i: int, j: int) -> int:
        if i == 0:
            return j
        if j == 0:
            return i
        if a[i - 1] == b[j - 1]:
            return d(i - 1, j - 1)
        return 1 + min(d(i - 1, j), d(i, j - 1), d(i - 1, j - 1))

    with recursion_depth(len(a) + len(b)):
        distance = d(len(a), len(b))
        script = _trace(a, b, d)
    return EditResult(distance, script)


def tabulated(a: str, b: str) -> EditResult:
    """Bottom-up over the full (len(a)+1) x (len(b)+1) grid."""
    m, n = len(a), len(b)
    grid = [[0] * (n + 1) for _ in range(m + 1)]
    for i in range(m + 1):
        grid[i][0] = i
    for j in range(n + 1):
        grid[0][j] = j
    for i in range(1, m + 1):
        ai, row, above = a[i - 1], grid[i], grid[i - 1]
        for j in range(1, n + 1):
            if ai == b[j - 1]:
                row[j] = above[j - 1]
            else:
                row[j] = 1 + min(above[j], row[j - 1], above[j - 1])
    return EditResult(grid[m][n], _trace(a, b, lambda i, j: grid[i][j]))


def two_row(a: str, b: str) -> EditResult:
    """Bottom-up keeping only two rows: O(min(len)) memory, distance only."""
    if len(b) > len(a):
        a, b = b, a  # distance is symmetric; keep rows as short as possible
    prev = list(range(len(b) + 1))
    for i in range(1, len(a) + 1):
        cur = [i] + [0] * len(b)
        ai = a[i - 1]
        for j in range(1, len(b) + 1):
            if ai == b[j - 1]:
                cur[j] = prev[j - 1]
            else:
                cur[j] = 1 + min(prev[j], cur[j - 1], prev[j - 1])
        prev = cur
    return EditResult(prev[-1], None)
