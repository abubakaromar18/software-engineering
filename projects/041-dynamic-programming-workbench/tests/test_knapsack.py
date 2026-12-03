import random

import pytest
from oracles import knapsack_brute

from dpbench.problems.knapsack import Item, memoized, space_optimized, tabulated

SOLVERS = [memoized, tabulated, space_optimized]
CLASSIC = [Item(5, 10), Item(4, 40), Item(6, 30), Item(3, 50)]


@pytest.mark.parametrize("solve", SOLVERS)
def test_classic_instance(solve):
    assert solve(CLASSIC, 10).value == 90


@pytest.mark.parametrize("solve", [memoized, tabulated])
def test_reconstruction_is_feasible_and_optimal(solve):
    res = solve(CLASSIC, 10)
    assert res.chosen == (1, 3)
    assert sum(CLASSIC[i].weight for i in res.chosen) <= 10
    assert sum(CLASSIC[i].value for i in res.chosen) == res.value


def test_space_optimized_does_not_reconstruct():
    assert space_optimized(CLASSIC, 10).chosen is None


@pytest.mark.parametrize("solve", SOLVERS)
def test_edge_cases(solve):
    assert solve([], 10).value == 0
    assert solve(CLASSIC, 0).value == 0
    assert solve([Item(11, 99)], 10).value == 0  # item never fits


@pytest.mark.parametrize("solve", SOLVERS)
def test_each_item_used_at_most_once(solve):
    # An unbounded knapsack would take the single item three times.
    assert solve([Item(1, 5)], 3).value == 5


@pytest.mark.parametrize("seed", range(25))
def test_matches_brute_force(seed):
    rng = random.Random(seed)
    items = [Item(rng.randint(1, 10), rng.randint(0, 30)) for _ in range(rng.randint(0, 9))]
    cap = rng.randint(0, 30)
    expected = knapsack_brute(items, cap)
    for solve in SOLVERS:
        res = solve(items, cap)
        assert res.value == expected
        if res.chosen is not None:
            assert sum(items[i].weight for i in res.chosen) <= cap
            assert sum(items[i].value for i in res.chosen) == expected


@pytest.mark.parametrize("solve", SOLVERS)
def test_rejects_invalid_input(solve):
    with pytest.raises(ValueError):
        solve(CLASSIC, -1)
    with pytest.raises(ValueError):
        solve([Item(0, 5)], 5)


def test_memoized_handles_deep_recursion():
    items = [Item(1, 1)] * 3000  # recursion depth 3000 > default limit
    assert memoized(items, 50).value == 50
