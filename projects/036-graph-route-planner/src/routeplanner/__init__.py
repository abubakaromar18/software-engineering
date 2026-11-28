"""Shortest-path route planning on city graphs: Dijkstra, A* and Bellman-Ford."""

from collections.abc import Callable

from routeplanner.bellman_ford import NegativeCycleError, bellman_ford
from routeplanner.graph import Edge, Graph, GraphError, Node
from routeplanner.loader import BUNDLED_MAPS, MapFormatError, load_map
from routeplanner.result import PathResult
from routeplanner.search import NegativeWeightError, astar, dijkstra

Algorithm = Callable[[Graph, str, str], PathResult]

#: Name -> implementation; the CLI and ``compare`` are driven from this table.
ALGORITHMS: dict[str, Algorithm] = {
    "dijkstra": dijkstra,
    "astar": astar,
    "bellman-ford": bellman_ford,
}

__all__ = [
    "ALGORITHMS",
    "BUNDLED_MAPS",
    "Edge",
    "Graph",
    "GraphError",
    "MapFormatError",
    "NegativeCycleError",
    "NegativeWeightError",
    "Node",
    "PathResult",
    "astar",
    "bellman_ford",
    "dijkstra",
    "load_map",
]
