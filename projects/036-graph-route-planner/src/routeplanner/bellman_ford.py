"""Bellman-Ford: shortest paths with negative weights, plus cycle detection.

Every round relaxes all edges. After ``V - 1`` rounds every shortest simple path
(at most ``V - 1`` edges) is final. If a ``V``-th round still improves something,
a negative cycle is reachable from the source, and "shortest path" is undefined
for anything it can reach. We stop early when a round changes nothing, which
makes the common case far cheaper than the ``O(V * E)`` worst case.
"""

from __future__ import annotations

import math

from routeplanner.graph import Graph, GraphError
from routeplanner.result import PathResult, not_found, reconstruct


class NegativeCycleError(GraphError):
    """A negative-weight cycle is reachable from the source."""

    def __init__(self, cycle: tuple[str, ...]) -> None:
        self.cycle = cycle
        super().__init__("negative cycle reachable from source: " + " -> ".join(cycle))


def bellman_ford(graph: Graph, source: str, target: str) -> PathResult:
    graph.node(source)
    graph.node(target)
    edges = list(graph.edges())
    dist: dict[str, float] = {n.id: math.inf for n in graph.nodes()}
    previous: dict[str, str | None] = {n.id: None for n in graph.nodes()}
    dist[source] = 0.0
    relaxations = 0

    for _ in range(len(graph) - 1):
        changed = False
        for e in edges:
            if dist[e.source] == math.inf:
                continue
            relaxations += 1
            if dist[e.source] + e.weight < dist[e.target]:
                dist[e.target] = dist[e.source] + e.weight
                previous[e.target] = e.source
                changed = True
        if not changed:
            break
    else:
        # Only reached when all V-1 rounds made progress: check for a cycle.
        for e in edges:
            if dist[e.source] != math.inf and dist[e.source] + e.weight < dist[e.target]:
                previous[e.target] = e.source
                raise NegativeCycleError(_extract_cycle(previous, e.target, len(graph)))

    reached = tuple(node for node, d in dist.items() if d != math.inf)
    if dist[target] == math.inf:
        return not_found("bellman-ford", source, target, relaxations, reached)
    path = reconstruct(previous, source, target)
    return PathResult("bellman-ford", source, target, path, dist[target], relaxations, reached)


def _extract_cycle(previous: dict[str, str | None], start: str, size: int) -> tuple[str, ...]:
    """Recover the cycle from a node whose distance still improved.

    That node may hang *off* the cycle, so step back ``V`` times first: that is
    guaranteed to land on the cycle itself. Then walk until we return.
    """
    node = start
    for _ in range(size):
        parent = previous[node]
        assert parent is not None
        node = parent
    cycle = [node]
    current = previous[node]
    while current != node:
        assert current is not None
        cycle.append(current)
        current = previous[current]
    cycle.append(node)
    cycle.reverse()
    return tuple(cycle)
