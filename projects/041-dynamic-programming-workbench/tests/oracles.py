"""Brute-force reference implementations used to check the DP solvers on small inputs."""

from __future__ import annotations

from itertools import combinations, product

from dpbench.problems.knapsack import Item


def knapsack_brute(items: list[Item], capacity: int) -> int:
    best = 0
    for mask in product((0, 1), repeat=len(items)):
        weight = sum(i.weight for i, m in zip(items, mask) if m)
        if weight <= capacity:
            best = max(best, sum(i.value for i, m in zip(items, mask) if m))
    return best


def lis_brute(seq: list[int]) -> int:
    for k in range(len(seq), 0, -1):
        for idx in combinations(range(len(seq)), k):
            if all(seq[a] < seq[b] for a, b in zip(idx, idx[1:])):
                return k
    return 0


def edit_brute(a: str, b: str) -> int:
    """Naive exponential recursion straight from the definition."""
    if not a:
        return len(b)
    if not b:
        return len(a)
    if a[0] == b[0]:
        return edit_brute(a[1:], b[1:])
    return 1 + min(edit_brute(a[1:], b), edit_brute(a, b[1:]), edit_brute(a[1:], b[1:]))
