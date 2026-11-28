import math

import pytest
from conftest import floyd_warshall, random_graph

from routeplanner import (
    ALGORITHMS,
    Graph,
    GraphError,
    NegativeCycleError,
    NegativeWeightError,
    astar,
    bellman_ford,
    dijkstra,
)
from routeplanner.heuristics import admissible_scale, euclidean, manhattan, zero

ALL = list(ALGORITHMS.values())


@pytest.mark.parametrize("algorithm", ALL)
def test_diamond_shortest_path(diamond, algorithm):
    r = algorithm(diamond, "S", "T")
    assert r.path == ("S", "A", "T")
    assert r.cost == pytest.approx(3.0)
    assert r.hops == 2 and r.found


@pytest.mark.parametrize("algorithm", ALL)
def test_source_equals_target(diamond, algorithm):
    r = algorithm(diamond, "A", "A")
    assert r.path == ("A",) and r.cost == 0 and r.hops == 0


@pytest.mark.parametrize("algorithm", ALL)
def test_unreachable_target(diamond, algorithm):
    r = algorithm(diamond, "S", "Z")
    assert not r.found
    assert r.path == () and math.isinf(r.cost)


@pytest.mark.parametrize("algorithm", ALL)
def test_unknown_node_raises(diamond, algorithm):
    with pytest.raises(GraphError):
        algorithm(diamond, "S", "nope")


@pytest.mark.parametrize("algorithm", ALL)
def test_respects_one_way_streets(riverton, algorithm):
    # The Express Hwy runs Station -> Zoo only, so going south takes longer.
    north = algorithm(riverton, "ST", "ZO")
    south = algorithm(riverton, "ZO", "ST")
    assert north.path == ("ST", "ZO")
    assert south.cost > north.cost and ("ZO", "ST") != south.path[-2:][::-1]


@pytest.mark.parametrize("seed", range(12))
def test_all_algorithms_agree_with_floyd_warshall(seed):
    g = random_graph(seed)
    reference = floyd_warshall(g)
    ids = [n.id for n in g.nodes()]
    for source in ids[:5]:
        for target in ids:
            expected = reference[source, target]
            for algorithm in ALL:
                r = algorithm(g, source, target)
                if math.isinf(expected):
                    assert not r.found
                else:
                    assert r.cost == pytest.approx(expected)
                    # The reported cost must equal the cost of the path returned.
                    assert g.path_cost(r.path) == pytest.approx(r.cost)


@pytest.mark.parametrize("seed", range(8))
def test_bellman_ford_with_negative_weights_matches_reference(seed):
    g = random_graph(seed, n=15, p=0.25, negative=True)
    assert g.has_negative_edges()
    reference = floyd_warshall(g)
    for target in (n.id for n in g.nodes()):
        r = bellman_ford(g, "n0", target)
        expected = reference["n0", target]
        if math.isinf(expected):
            assert not r.found
        else:
            assert r.cost == pytest.approx(expected)
            assert g.path_cost(r.path) == pytest.approx(r.cost)


def test_rebate_map_takes_the_paid_pickup(rebates):
    r = bellman_ford(rebates, "DEPOT", "HQ")
    assert r.path == ("DEPOT", "B", "A", "C", "D", "HQ")
    assert r.cost == pytest.approx(3)


@pytest.mark.parametrize("algorithm", [dijkstra, astar])
def test_best_first_rejects_negative_weights(rebates, algorithm):
    with pytest.raises(NegativeWeightError, match="bellman-ford"):
        algorithm(rebates, "DEPOT", "HQ")


def _cycle_graph() -> Graph:
    g = Graph()
    for i, node_id in enumerate("SABCT"):
        g.add_node(node_id, i, 0)
    g.add_edge("S", "A", 1, bidirectional=False)
    g.add_edge("A", "B", 1, bidirectional=False)
    g.add_edge("B", "C", -3, bidirectional=False)
    g.add_edge("C", "A", 1, bidirectional=False)  # A -> B -> C -> A costs -1
    g.add_edge("C", "T", 1, bidirectional=False)
    return g


def test_bellman_ford_reports_the_negative_cycle():
    with pytest.raises(NegativeCycleError) as info:
        bellman_ford(_cycle_graph(), "S", "T")
    cycle = info.value.cycle
    assert cycle[0] == cycle[-1]
    assert set(cycle) == {"A", "B", "C"}
    g = _cycle_graph()
    assert g.path_cost(cycle) < 0


def test_unreachable_negative_cycle_is_ignored():
    g = _cycle_graph()
    g.add_node("X", 9, 9)
    g.add_node("Y", 9, 8)
    g.add_edge("X", "Y", 2, bidirectional=False)
    r = bellman_ford(g, "X", "Y")
    assert r.cost == 2


def test_bellman_ford_stops_early_when_converged(diamond):
    r = bellman_ford(diamond, "S", "T")
    worst_case = (len(diamond) - 1) * diamond.edge_count
    assert r.expanded < worst_case


# ------------------------------------------------------------------ A* specifics
def test_astar_explores_no_more_than_dijkstra(riverton):
    for target in ("HL", "UN", "AP", "SD"):
        a, d = astar(riverton, "HB", target), dijkstra(riverton, "HB", target)
        assert a.cost == pytest.approx(d.cost)
        assert a.expanded <= d.expanded
    assert astar(riverton, "HB", "HL").expanded < dijkstra(riverton, "HB", "HL").expanded


def test_astar_with_zero_heuristic_is_dijkstra(riverton):
    a = astar(riverton, "HB", "HL", heuristic=zero)
    d = dijkstra(riverton, "HB", "HL")
    assert a.explored == d.explored


def test_admissible_scale_is_tight_lower_bound(riverton):
    s = admissible_scale(riverton)
    assert 0 < s < 1  # the Express Hwy is faster than "1 minute per unit"
    for e in riverton.edges():
        assert e.weight >= s * riverton.distance(e.source, e.target) - 1e-9


def test_admissible_scale_is_zero_with_non_positive_edges(rebates):
    assert admissible_scale(rebates) == 0


def test_inadmissible_heuristic_can_return_a_worse_path(riverton):
    # A heavily over-weighted heuristic is greedy: fast, but not optimal.
    greedy = astar(riverton, "HB", "HL", heuristic=euclidean(riverton, scale=50))
    optimal = dijkstra(riverton, "HB", "HL")
    assert greedy.found
    assert greedy.cost >= optimal.cost
    assert greedy.expanded <= optimal.expanded


def test_manhattan_and_negative_scales():
    g = Graph()
    g.add_node("a", 0, 0)
    g.add_node("b", 3, 4)
    assert manhattan(g)("a", "b") == 7
    with pytest.raises(ValueError):
        euclidean(g, -1)
    with pytest.raises(ValueError):
        manhattan(g, -1)


def test_results_are_deterministic(riverton):
    runs = {dijkstra(riverton, "HB", "HL").explored for _ in range(5)}
    assert len(runs) == 1
