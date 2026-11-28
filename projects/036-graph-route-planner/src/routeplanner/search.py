"""Dijkstra and A*, built on one best-first search core.

Dijkstra is A* with ``h = 0``; sharing the core keeps the priority-queue logic
in one place and makes the comparison between the two honest: any difference in
work done comes from the heuristic alone.

The frontier is a binary heap with *lazy deletion*: instead of a decrease-key
operation (which :mod:`heapq` lacks) we push a fresh entry and skip stale ones
when they surface. That costs ``O(E log E)`` instead of ``O(E log V)`` - the
same asymptotically, since ``log E <= 2 log V``.
"""

from __future__ import annotations

import heapq
import itertools
import math

from routeplanner.graph import Graph, GraphError
from routeplanner.heuristics import Heuristic, calibrated_euclidean, zero
from routeplanner.result import PathResult, not_found, reconstruct


class NegativeWeightError(GraphError):
    """Dijkstra/A* cannot handle negative weights; use Bellman-Ford instead."""


def _best_first(
    graph: Graph, source: str, target: str, heuristic: Heuristic, algorithm: str
) -> PathResult:
    graph.node(source)
    graph.node(target)
    if graph.has_negative_edges():
        raise NegativeWeightError(
            f"{algorithm} requires non-negative weights; use bellman-ford for this graph"
        )

    dist: dict[str, float] = {source: 0.0}
    previous: dict[str, str | None] = {source: None}
    settled: dict[str, None] = {}  # insertion-ordered set: records settle order
    # The counter breaks ties so the heap never compares node ids, which keeps
    # ordering stable (FIFO among equal priorities) and deterministic.
    tie = itertools.count()
    frontier: list[tuple[float, int, str]] = [(heuristic(source, target), next(tie), source)]

    while frontier:
        _, _, node = heapq.heappop(frontier)
        if node in settled:
            continue  # stale entry left behind by lazy deletion
        settled[node] = None
        if node == target:
            path = reconstruct(previous, source, target)
            return PathResult(
                algorithm, source, target, path, dist[target], len(settled), tuple(settled)
            )

        for edge in graph.neighbors(node):
            if edge.target in settled:
                continue
            candidate = dist[node] + edge.weight
            if candidate < dist.get(edge.target, math.inf):
                dist[edge.target] = candidate
                previous[edge.target] = node
                priority = candidate + heuristic(edge.target, target)
                heapq.heappush(frontier, (priority, next(tie), edge.target))

    return not_found(algorithm, source, target, len(settled), tuple(settled))


def dijkstra(graph: Graph, source: str, target: str) -> PathResult:
    """Shortest path for non-negative weights in ``O((V + E) log V)``."""
    return _best_first(graph, source, target, zero, "dijkstra")


def astar(graph: Graph, source: str, target: str, heuristic: Heuristic | None = None) -> PathResult:
    """A* search; defaults to a Euclidean heuristic calibrated to be consistent.

    Pass your own ``heuristic`` to experiment. An inadmissible one still returns
    *a* path quickly, but it may not be the cheapest - which is exactly the
    trade-off weighted A* exploits in games and robotics.
    """
    h = heuristic if heuristic is not None else calibrated_euclidean(graph)
    return _best_first(graph, source, target, h, "astar")
