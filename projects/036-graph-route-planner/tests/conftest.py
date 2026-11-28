import random

import pytest

from routeplanner import Graph, load_map


@pytest.fixture
def riverton() -> Graph:
    return load_map("riverton")


@pytest.fixture
def rebates() -> Graph:
    return load_map("rebates")


@pytest.fixture
def diamond() -> Graph:
    r"""S -> A -> T costs 2, S -> B -> T costs 3, plus an isolated node Z.

         A
        / \
       S   T     Z
        \ /
         B
    """
    g = Graph("diamond")
    for node_id, x, y in [("S", 0, 1), ("A", 1, 2), ("B", 1, 0), ("T", 2, 1), ("Z", 5, 5)]:
        g.add_node(node_id, x, y)
    g.add_edge("S", "A", 1.5)
    g.add_edge("A", "T", 1.5)
    g.add_edge("S", "B", 1.5)
    g.add_edge("B", "T", 2.0)
    return g


def random_graph(seed: int, n: int = 25, p: float = 0.15, negative: bool = False) -> Graph:
    """Random directed geometric graph; weights >= euclidean length unless negative."""
    rng = random.Random(seed)
    g = Graph(f"random-{seed}")
    for i in range(n):
        g.add_node(f"n{i}", rng.uniform(0, 100), rng.uniform(0, 100))
    for i in range(n):
        for j in range(n):
            if i != j and rng.random() < p:
                u, v = f"n{i}", f"n{j}"
                if negative:
                    # Only edges from lower to higher index may be negative: a DAG
                    # of negative edges can never close a negative cycle on its own,
                    # and every backward edge is large enough to outweigh them.
                    w = rng.uniform(-20, 30) if i < j else rng.uniform(25 * n, 30 * n)
                else:
                    w = g.distance(u, v) * rng.uniform(1.0, 2.0)
                g.add_edge(u, v, w, bidirectional=False)
    return g


def floyd_warshall(g: Graph) -> dict[tuple[str, str], float]:
    """Independent O(V^3) reference used to cross-check every algorithm."""
    ids = [n.id for n in g.nodes()]
    inf = float("inf")
    d = {(a, b): (0.0 if a == b else inf) for a in ids for b in ids}
    for e in g.edges():
        d[e.source, e.target] = min(d[e.source, e.target], e.weight)
    for k in ids:
        for i in ids:
            for j in ids:
                d[i, j] = min(d[i, j], d[i, k] + d[k, j])
    return d
