"""Problem registry: binds each problem's solvers to an input generator and an answer key.

The registry is the single seam between the algorithms and the tooling (CLI,
benchmarks, tests). Adding a new problem means writing its module and one
``Problem`` entry here; nothing else needs to change.
"""

from __future__ import annotations

import random
from dataclasses import dataclass
from typing import Any, Callable, Mapping

from dpbench.problems import edit_distance, knapsack, lis

Args = tuple[Any, ...]


@dataclass(frozen=True)
class Solver:
    name: str
    fn: Callable[..., Any]
    style: str  # "top-down", "bottom-up", ...
    time: str  # asymptotic time
    space: str  # asymptotic extra space


@dataclass(frozen=True)
class Problem:
    name: str
    summary: str
    solvers: Mapping[str, Solver]
    # Builds a random instance whose difficulty scales with ``size``.
    make_args: Callable[[int, random.Random], Args]
    # Extracts the part of a result every solver must agree on.
    answer: Callable[[Any], Any]
    size_meaning: str


def _knapsack_args(size: int, rng: random.Random) -> Args:
    items = [knapsack.Item(rng.randint(1, 20), rng.randint(1, 100)) for _ in range(size)]
    capacity = sum(i.weight for i in items) // 2
    return (items, capacity)


def _edit_args(size: int, rng: random.Random) -> Args:
    alphabet = "ACGT"
    a = "".join(rng.choice(alphabet) for _ in range(size))
    b = "".join(rng.choice(alphabet) for _ in range(size))
    return (a, b)


def _lis_args(size: int, rng: random.Random) -> Args:
    return ([rng.randint(0, size * 4) for _ in range(size)],)


def _solvers(*solvers: Solver) -> dict[str, Solver]:
    return {s.name: s for s in solvers}


PROBLEMS: dict[str, Problem] = {
    "knapsack": Problem(
        name="knapsack",
        summary="0/1 knapsack: maximise value within a weight capacity",
        solvers=_solvers(
            Solver("memoized", knapsack.memoized, "top-down", "O(nW)", "O(nW) cache + O(n) stack"),
            Solver("tabulated", knapsack.tabulated, "bottom-up", "O(nW)", "O(nW)"),
            Solver("space-optimized", knapsack.space_optimized, "bottom-up, 1 row", "O(nW)", "O(W)"),
        ),
        make_args=_knapsack_args,
        answer=lambda r: r.value,
        size_meaning="number of items (capacity = half the total weight)",
    ),
    "edit-distance": Problem(
        name="edit-distance",
        summary="Levenshtein distance with an edit script",
        solvers=_solvers(
            Solver("memoized", edit_distance.memoized, "top-down", "O(mn)", "O(mn) cache + O(m+n) stack"),
            Solver("tabulated", edit_distance.tabulated, "bottom-up", "O(mn)", "O(mn)"),
            Solver("two-row", edit_distance.two_row, "bottom-up, 2 rows", "O(mn)", "O(min(m,n))"),
        ),
        make_args=_edit_args,
        answer=lambda r: r.distance,
        size_meaning="length of each random DNA string",
    ),
    "lis": Problem(
        name="lis",
        summary="Longest strictly increasing subsequence",
        solvers=_solvers(
            Solver("memoized", lis.memoized, "top-down", "O(n^2)", "O(n)"),
            Solver("tabulated", lis.tabulated, "bottom-up", "O(n^2)", "O(n)"),
            Solver("patience", lis.patience, "greedy + binary search", "O(n log n)", "O(n)"),
        ),
        make_args=_lis_args,
        answer=lambda r: r.length,
        size_meaning="length of the random integer sequence",
    ),
}


def get_problem(name: str) -> Problem:
    try:
        return PROBLEMS[name]
    except KeyError:
        known = ", ".join(sorted(PROBLEMS))
        raise KeyError(f"unknown problem {name!r}; choose from: {known}") from None
