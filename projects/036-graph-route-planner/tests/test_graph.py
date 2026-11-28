import math

import pytest

from routeplanner import Graph, GraphError


def test_bidirectional_edges_are_stored_both_ways():
    g = Graph()
    g.add_node("a", 0, 0)
    g.add_node("b", 3, 4)
    g.add_edge("a", "b", 7, name="Main")
    assert [e.target for e in g.neighbors("a")] == ["b"]
    assert [e.target for e in g.neighbors("b")] == ["a"]
    assert g.edge_count == 2
    assert g.distance("a", "b") == 5


def test_oneway_edge():
    g = Graph()
    g.add_node("a", 0, 0)
    g.add_node("b", 1, 0)
    g.add_edge("a", "b", 1, bidirectional=False)
    assert g.neighbors("b") == []


def test_edge_picks_cheapest_parallel_road():
    g = Graph()
    g.add_node("a", 0, 0)
    g.add_node("b", 1, 0)
    g.add_edge("a", "b", 5, name="slow")
    g.add_edge("a", "b", 2, name="fast")
    assert g.edge("a", "b").name == "fast"
    assert g.path_cost(("a", "b", "a")) == 4


@pytest.mark.parametrize(
    "action",
    [
        lambda g: g.add_node("a", 1, 1),
        lambda g: g.add_node("", 1, 1),
        lambda g: g.add_node("c", math.nan, 1),
        lambda g: g.add_edge("a", "missing", 1),
        lambda g: g.add_edge("a", "b", math.inf),
        lambda g: g.add_edge("a", "a", 1),
        lambda g: g.neighbors("missing"),
        lambda g: g.edge("b", "a"),
    ],
)
def test_invalid_operations_raise(action):
    g = Graph()
    g.add_node("a", 0, 0)
    g.add_node("b", 1, 0)
    g.add_edge("a", "b", 1, bidirectional=False)
    with pytest.raises(GraphError):
        action(g)
