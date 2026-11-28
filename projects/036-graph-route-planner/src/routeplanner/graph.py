"""Weighted directed graph with planar node coordinates.

The graph is an adjacency list: ``O(V + E)`` memory and ``O(deg(v))`` neighbour
iteration, which is what every search algorithm in this package needs. Nodes
carry ``(x, y)`` coordinates so that A* can compute a geometric heuristic and
the renderer can lay the map out on a terminal canvas.
"""

from __future__ import annotations

import math
from collections.abc import Iterator
from dataclasses import dataclass
from itertools import pairwise


class GraphError(ValueError):
    """Raised for structurally invalid graphs or references to unknown nodes."""


@dataclass(frozen=True, slots=True)
class Node:
    id: str
    x: float
    y: float
    name: str = ""

    @property
    def label(self) -> str:
        return self.name or self.id


@dataclass(frozen=True, slots=True)
class Edge:
    source: str
    target: str
    weight: float
    name: str = ""


class Graph:
    """A directed graph; two-way streets are stored as a pair of edges."""

    def __init__(self, name: str = "") -> None:
        self.name = name
        self._nodes: dict[str, Node] = {}
        self._adjacency: dict[str, list[Edge]] = {}

    # ----------------------------------------------------------------- building
    def add_node(self, node_id: str, x: float, y: float, name: str = "") -> Node:
        if not node_id:
            raise GraphError("node id must be a non-empty string")
        if node_id in self._nodes:
            raise GraphError(f"duplicate node id {node_id!r}")
        if not (math.isfinite(x) and math.isfinite(y)):
            raise GraphError(f"node {node_id!r} has non-finite coordinates")
        node = Node(node_id, float(x), float(y), name)
        self._nodes[node_id] = node
        self._adjacency[node_id] = []
        return node

    def add_edge(
        self,
        source: str,
        target: str,
        weight: float,
        *,
        name: str = "",
        bidirectional: bool = True,
    ) -> None:
        """Add a road. Negative weights are allowed (only Bellman-Ford accepts them)."""
        self._require(source)
        self._require(target)
        if not math.isfinite(weight):
            raise GraphError(f"edge {source}->{target} has non-finite weight {weight!r}")
        if source == target:
            raise GraphError(f"self-loop on {source!r} is not a meaningful road")
        self._adjacency[source].append(Edge(source, target, float(weight), name))
        if bidirectional:
            self._adjacency[target].append(Edge(target, source, float(weight), name))

    # ------------------------------------------------------------------ queries
    def node(self, node_id: str) -> Node:
        self._require(node_id)
        return self._nodes[node_id]

    def neighbors(self, node_id: str) -> list[Edge]:
        self._require(node_id)
        return self._adjacency[node_id]

    def nodes(self) -> Iterator[Node]:
        return iter(self._nodes.values())

    def edges(self) -> Iterator[Edge]:
        for out in self._adjacency.values():
            yield from out

    def edge(self, source: str, target: str) -> Edge:
        """Cheapest edge ``source -> target`` (parallel roads are permitted)."""
        candidates = [e for e in self.neighbors(source) if e.target == target]
        if not candidates:
            raise GraphError(f"no edge {source}->{target}")
        return min(candidates, key=lambda e: e.weight)

    def has_negative_edges(self) -> bool:
        return any(e.weight < 0 for e in self.edges())

    def distance(self, a: str, b: str) -> float:
        """Straight-line distance between two nodes' coordinates."""
        na, nb = self.node(a), self.node(b)
        return math.hypot(na.x - nb.x, na.y - nb.y)

    def path_cost(self, path: tuple[str, ...]) -> float:
        """Sum of the cheapest edges along ``path``; validates every hop exists."""
        return sum(self.edge(u, v).weight for u, v in pairwise(path))

    def __contains__(self, node_id: object) -> bool:
        return node_id in self._nodes

    def __len__(self) -> int:
        return len(self._nodes)

    @property
    def edge_count(self) -> int:
        return sum(len(out) for out in self._adjacency.values())

    def _require(self, node_id: str) -> None:
        if node_id not in self._nodes:
            raise GraphError(f"unknown node {node_id!r}")
