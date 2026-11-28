"""A* heuristics and how to keep them admissible.

A heuristic ``h(n)`` estimates the remaining cost from ``n`` to the goal. A* is
optimal when ``h`` is *admissible* (never over-estimates) and needs no node
re-expansion when ``h`` is *consistent* (``h(u) <= w(u, v) + h(v)``).

Straight-line distance is admissible only if edge weights are at least the
geometric length of the road. Weights are often something else (minutes, fuel,
tolls), so :func:`calibrated_euclidean` measures the smallest
``weight / length`` ratio over all edges and scales by it. Because every edge
then satisfies ``w(u, v) >= s * |uv|``, the triangle inequality makes
``s * |n goal|`` both admissible and consistent for any path.
"""

from __future__ import annotations

from collections.abc import Callable

from routeplanner.graph import Graph

Heuristic = Callable[[str, str], float]


def zero(_node: str, _goal: str) -> float:
    """The trivial heuristic; A* with it is exactly Dijkstra."""
    return 0.0


def euclidean(graph: Graph, scale: float = 1.0) -> Heuristic:
    """Straight-line distance times ``scale``."""
    if scale < 0:
        raise ValueError("heuristic scale must be non-negative")

    def h(node: str, goal: str) -> float:
        return scale * graph.distance(node, goal)

    return h


def manhattan(graph: Graph, scale: float = 1.0) -> Heuristic:
    """``|dx| + |dy|`` times ``scale``; admissible on axis-aligned street grids only."""
    if scale < 0:
        raise ValueError("heuristic scale must be non-negative")

    def h(node: str, goal: str) -> float:
        a, b = graph.node(node), graph.node(goal)
        return scale * (abs(a.x - b.x) + abs(a.y - b.y))

    return h


def admissible_scale(graph: Graph) -> float:
    """Largest ``s`` with ``w(u, v) >= s * |uv|`` for every edge (0 if none fits).

    Returns 0 when any edge is non-positive, since no positive scale can then be
    a lower bound; the resulting heuristic degrades A* gracefully into Dijkstra.
    """
    best = float("inf")
    for edge in graph.edges():
        if edge.weight <= 0:
            return 0.0
        length = graph.distance(edge.source, edge.target)
        if length > 0:
            best = min(best, edge.weight / length)
    return 0.0 if best == float("inf") else best


def calibrated_euclidean(graph: Graph) -> Heuristic:
    """Euclidean distance scaled so it is guaranteed consistent for ``graph``."""
    return euclidean(graph, admissible_scale(graph))
