"""The value every search algorithm returns."""

from __future__ import annotations

import math
from collections.abc import Mapping
from dataclasses import dataclass


@dataclass(frozen=True, slots=True)
class PathResult:
    """Outcome of a single-pair shortest-path query.

    ``expanded`` counts the nodes an algorithm *settled* (popped and processed)
    for Dijkstra/A*, and the number of edge relaxations for Bellman-Ford. The two
    are not directly comparable, but each is the natural unit of work for its
    algorithm and is what ``compare`` reports. ``explored`` lists the nodes the
    search touched (in settle order for best-first search) for visualisation.
    """

    algorithm: str
    source: str
    target: str
    path: tuple[str, ...]
    cost: float
    expanded: int
    explored: tuple[str, ...] = ()

    @property
    def found(self) -> bool:
        return bool(self.path)

    @property
    def hops(self) -> int:
        return max(len(self.path) - 1, 0)


def reconstruct(previous: Mapping[str, str | None], source: str, target: str) -> tuple[str, ...]:
    """Walk predecessor links back from ``target``; empty tuple if unreachable."""
    if target != source and previous.get(target) is None:
        return ()
    path = [target]
    while path[-1] != source:
        parent = previous[path[-1]]
        assert parent is not None, "predecessor chain broken"
        path.append(parent)
    path.reverse()
    return tuple(path)


def not_found(
    algorithm: str, source: str, target: str, expanded: int, explored: tuple[str, ...]
) -> PathResult:
    return PathResult(algorithm, source, target, (), math.inf, expanded, explored)
