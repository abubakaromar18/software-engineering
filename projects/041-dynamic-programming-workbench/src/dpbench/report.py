"""Plain-text rendering of benchmark results (no third-party dependencies)."""

from __future__ import annotations

from collections import defaultdict
from typing import Sequence

from dpbench.registry import Problem
from dpbench.timing import Measurement


def _fmt_ms(seconds: float) -> str:
    return f"{seconds * 1000:,.2f}"


def _table(headers: list[str], rows: list[list[str]]) -> str:
    widths = [max(len(h), *(len(r[i]) for r in rows)) for i, h in enumerate(headers)]
    line = lambda cells: "  ".join(c.rjust(w) for c, w in zip(cells, widths))  # noqa: E731
    sep = "  ".join("-" * w for w in widths)
    return "\n".join([line(headers), sep, *(line(r) for r in rows)])


def render_comparison(problem: Problem, measurements: Sequence[Measurement]) -> str:
    """One row per size: median ms per solver plus slowdown relative to the fastest."""
    by_size: dict[int, dict[str, Measurement]] = defaultdict(dict)
    for m in measurements:
        by_size[m.size][m.solver] = m
    solvers = list(dict.fromkeys(m.solver for m in measurements))

    headers = ["size", "answer", *(f"{s} (ms)" for s in solvers), "fastest"]
    rows: list[list[str]] = []
    for size, row in by_size.items():
        fastest = min(row.values(), key=lambda m: m.median_s)
        cells = [str(size), str(fastest.answer)]
        for s in solvers:
            m = row[s]
            ratio = m.median_s / fastest.median_s if fastest.median_s > 0 else 1.0
            cells.append(f"{_fmt_ms(m.median_s)} ({ratio:.1f}x)")
        cells.append(fastest.solver)
        rows.append(cells)

    title = f"{problem.name}: {problem.summary}\nsize = {problem.size_meaning}; medians, slowdown vs fastest"
    return f"{title}\n\n{_table(headers, rows)}"


def render_solvers(problem: Problem) -> str:
    rows = [[s.name, s.style, s.time, s.space] for s in problem.solvers.values()]
    return f"{problem.name}: {problem.summary}\n" + _table(["solver", "style", "time", "space"], rows)
