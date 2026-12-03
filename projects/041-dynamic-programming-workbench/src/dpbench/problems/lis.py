"""Longest strictly increasing subsequence.

Quadratic recurrence (``L(i)`` = length of the LIS ending at index ``i``)::

    L(i) = 1 + max(L(j) for j < i if seq[j] < seq[i]), or 1 if no such j
    LIS  = max(L(i))

The patience-sorting solver replaces the inner max with a binary search for
O(n log n) total time.
"""

from __future__ import annotations

from bisect import bisect_left
from dataclasses import dataclass
from functools import lru_cache
from typing import Sequence

from dpbench.recursion import recursion_depth


@dataclass(frozen=True)
class LisResult:
    length: int
    subsequence: tuple[int, ...]


def _rebuild(seq: Sequence[int], parent: list[int], end: int) -> tuple[int, ...]:
    out: list[int] = []
    while end != -1:
        out.append(seq[end])
        end = parent[end]
    return tuple(reversed(out))


def memoized(seq: Sequence[int]) -> LisResult:
    """Top-down O(n^2): ``ending_at(i)`` recursively consults every earlier index."""
    n = len(seq)
    if n == 0:
        return LisResult(0, ())

    @lru_cache(maxsize=None)
    def ending_at(i: int) -> int:
        best = 1
        for j in range(i):
            if seq[j] < seq[i]:
                best = max(best, ending_at(j) + 1)
        return best

    with recursion_depth(n):
        # Evaluate in index order so the recursion stays shallow in practice;
        # the depth guard still covers callers that start from the end.
        lengths = [ending_at(i) for i in range(n)]

    parent = [-1] * n
    for i in range(n):
        for j in range(i):
            if seq[j] < seq[i] and lengths[j] + 1 == lengths[i]:
                parent[i] = j
                break
    end = max(range(n), key=lengths.__getitem__)
    return LisResult(lengths[end], _rebuild(seq, parent, end))


def tabulated(seq: Sequence[int]) -> LisResult:
    """Bottom-up O(n^2) with predecessor links for reconstruction."""
    n = len(seq)
    if n == 0:
        return LisResult(0, ())
    lengths = [1] * n
    parent = [-1] * n
    for i in range(n):
        for j in range(i):
            if seq[j] < seq[i] and lengths[j] + 1 > lengths[i]:
                lengths[i] = lengths[j] + 1
                parent[i] = j
    end = max(range(n), key=lengths.__getitem__)
    return LisResult(lengths[end], _rebuild(seq, parent, end))


def patience(seq: Sequence[int]) -> LisResult:
    """O(n log n): ``tails[k]`` is the smallest tail of any increasing run of length k+1.

    ``tails`` is always sorted, so the pile for each element is found with a
    binary search. ``bisect_left`` (not ``bisect_right``) enforces *strict*
    increase: an equal value replaces the existing tail instead of extending.
    """
    n = len(seq)
    tails: list[int] = []  # tail values, kept sorted
    tail_idx: list[int] = []  # index into seq of each tail
    parent = [-1] * n
    for i, x in enumerate(seq):
        k = bisect_left(tails, x)
        if k == len(tails):
            tails.append(x)
            tail_idx.append(i)
        else:
            tails[k] = x
            tail_idx[k] = i
        parent[i] = tail_idx[k - 1] if k > 0 else -1
    if not tails:
        return LisResult(0, ())
    return LisResult(len(tails), _rebuild(seq, parent, tail_idx[-1]))
