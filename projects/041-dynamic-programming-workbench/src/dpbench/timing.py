"""Benchmark harness: time every solver on identical inputs and cross-check answers.

Design notes
------------
* Every solver for a given size receives the *same* generated instance (seeded
  RNG), so differences come from the algorithm, not the data.
* Answers are compared before any timing is reported: a fast wrong answer is a
  bug, not a win, so disagreement raises ``DisagreementError``.
* We report the median of several repeats (robust to scheduler noise) and the
  best (closest to the true cost). Memoized solvers build a fresh cache on
  every call, so repeats never benefit from a warm cache.
"""

from __future__ import annotations

import random
import statistics
import time
from dataclasses import dataclass
from typing import Any, Callable, Sequence

from dpbench.registry import Problem


class DisagreementError(AssertionError):
    """Raised when solvers for the same problem return different answers."""


@dataclass(frozen=True)
class Measurement:
    solver: str
    size: int
    median_s: float
    best_s: float
    answer: Any


Clock = Callable[[], float]


def time_call(fn: Callable[..., Any], args: tuple, repeats: int, clock: Clock = time.perf_counter):
    """Run ``fn(*args)`` ``repeats`` times; return (result, list of durations)."""
    if repeats < 1:
        raise ValueError("repeats must be >= 1")
    durations: list[float] = []
    result: Any = None
    for _ in range(repeats):
        start = clock()
        result = fn(*args)
        durations.append(clock() - start)
    return result, durations


def benchmark(
    problem: Problem,
    sizes: Sequence[int],
    repeats: int = 3,
    seed: int = 0,
    solvers: Sequence[str] | None = None,
    clock: Clock = time.perf_counter,
) -> list[Measurement]:
    """Time the chosen solvers (default: all) of ``problem`` at each size."""
    names = list(solvers) if solvers else list(problem.solvers)
    unknown = [n for n in names if n not in problem.solvers]
    if unknown:
        raise KeyError(f"unknown solver(s) for {problem.name}: {', '.join(unknown)}")
    if any(s < 0 for s in sizes):
        raise ValueError("sizes must be non-negative")

    measurements: list[Measurement] = []
    for size in sizes:
        args = problem.make_args(size, random.Random(f"{seed}:{size}"))
        row: list[Measurement] = []
        for name in names:
            result, durations = time_call(problem.solvers[name].fn, args, repeats, clock)
            row.append(
                Measurement(
                    solver=name,
                    size=size,
                    median_s=statistics.median(durations),
                    best_s=min(durations),
                    answer=problem.answer(result),
                )
            )
        answers = {m.answer for m in row}
        if len(answers) > 1:
            detail = ", ".join(f"{m.solver}={m.answer!r}" for m in row)
            raise DisagreementError(f"{problem.name} size {size}: solvers disagree ({detail})")
        measurements.extend(row)
    return measurements
