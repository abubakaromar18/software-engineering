"""0/1 knapsack: choose a subset of items maximising value within a weight capacity.

Recurrence (items indexed from ``i`` onwards, remaining capacity ``c``)::

    best(i, c) = 0                                             if i == n
               = best(i+1, c)                                  if w[i] > c
               = max(best(i+1, c), v[i] + best(i+1, c - w[i])) otherwise

Three solvers share that recurrence and differ only in evaluation strategy.
"""

from __future__ import annotations

from dataclasses import dataclass
from functools import lru_cache
from typing import Sequence

from dpbench.recursion import recursion_depth


@dataclass(frozen=True)
class Item:
    weight: int
    value: int


@dataclass(frozen=True)
class KnapsackResult:
    value: int
    # Indices of chosen items in ascending order; ``None`` when the solver
    # trades reconstruction away for memory (see ``space_optimized``).
    chosen: tuple[int, ...] | None


def _validate(items: Sequence[Item], capacity: int) -> None:
    if capacity < 0:
        raise ValueError("capacity must be non-negative")
    for item in items:
        if item.weight <= 0 or item.value < 0:
            raise ValueError(f"invalid item {item!r}: weight must be > 0 and value >= 0")


def memoized(items: Sequence[Item], capacity: int) -> KnapsackResult:
    """Top-down: only visits (i, c) states reachable from (0, capacity)."""
    _validate(items, capacity)
    n = len(items)

    @lru_cache(maxsize=None)
    def best(i: int, c: int) -> int:
        if i == n:
            return 0
        skip = best(i + 1, c)
        item = items[i]
        if item.weight > c:
            return skip
        return max(skip, item.value + best(i + 1, c - item.weight))

    with recursion_depth(n):
        total = best(0, capacity)
        # Reconstruct by replaying the decisions the cache already knows.
        chosen: list[int] = []
        c = capacity
        for i, item in enumerate(items):
            if best(i, c) != best(i + 1, c):
                chosen.append(i)
                c -= item.weight
    return KnapsackResult(total, tuple(chosen))


def tabulated(items: Sequence[Item], capacity: int) -> KnapsackResult:
    """Bottom-up: fills the full (n+1) x (capacity+1) table, then walks it back."""
    _validate(items, capacity)
    n = len(items)
    # table[i][c] = best value using the first i items with capacity c.
    table = [[0] * (capacity + 1) for _ in range(n + 1)]
    for i, item in enumerate(items, start=1):
        prev, row = table[i - 1], table[i]
        for c in range(capacity + 1):
            row[c] = prev[c]
            if item.weight <= c:
                take = prev[c - item.weight] + item.value
                if take > row[c]:
                    row[c] = take

    chosen: list[int] = []
    c = capacity
    for i in range(n, 0, -1):
        if table[i][c] != table[i - 1][c]:
            chosen.append(i - 1)
            c -= items[i - 1].weight
    return KnapsackResult(table[n][capacity], tuple(reversed(chosen)))


def space_optimized(items: Sequence[Item], capacity: int) -> KnapsackResult:
    """Bottom-up with a single row: O(capacity) memory, value only.

    Iterating capacities downwards ensures each item is used at most once,
    because ``row[c - w]`` still holds the previous item's value.
    """
    _validate(items, capacity)
    row = [0] * (capacity + 1)
    for item in items:
        for c in range(capacity, item.weight - 1, -1):
            take = row[c - item.weight] + item.value
            if take > row[c]:
                row[c] = take
    return KnapsackResult(row[capacity], None)
