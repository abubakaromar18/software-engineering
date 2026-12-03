import random
import sys

import pytest
from oracles import edit_brute

from dpbench.problems.edit_distance import Edit, Op, apply_script, memoized, tabulated, two_row

SOLVERS = [memoized, tabulated, two_row]
WITH_SCRIPT = [memoized, tabulated]


@pytest.mark.parametrize("solve", SOLVERS)
@pytest.mark.parametrize(
    "a,b,expected",
    [
        ("kitten", "sitting", 3),
        ("flaw", "lawn", 2),
        ("", "", 0),
        ("", "abc", 3),
        ("abc", "", 3),
        ("same", "same", 0),
        ("intention", "execution", 5),
    ],
)
def test_known_distances(solve, a, b, expected):
    assert solve(a, b).distance == expected


@pytest.mark.parametrize("solve", WITH_SCRIPT)
def test_script_transforms_source_into_target(solve):
    res = solve("kitten", "sitting")
    assert apply_script("kitten", res.script) == "sitting"
    cost = sum(e.op is not Op.KEEP for e in res.script)
    assert cost == res.distance


def test_two_row_has_no_script():
    assert two_row("abc", "abd").script is None


@pytest.mark.parametrize("seed", range(40))
def test_matches_brute_force_and_scripts_replay(seed):
    rng = random.Random(seed)
    a = "".join(rng.choice("ab") for _ in range(rng.randint(0, 7)))
    b = "".join(rng.choice("ab") for _ in range(rng.randint(0, 7)))
    expected = edit_brute(a, b)
    for solve in SOLVERS:
        res = solve(a, b)
        assert res.distance == expected
        if res.script is not None:
            assert apply_script(a, res.script) == b


@pytest.mark.parametrize("solve", SOLVERS)
def test_symmetric(solve):
    assert solve("sunday", "saturday").distance == solve("saturday", "sunday").distance


def test_apply_script_rejects_mismatched_script():
    with pytest.raises(ValueError):
        apply_script("abc", (Edit(Op.KEEP, "x", "x"),))
    with pytest.raises(ValueError):
        apply_script("abc", (Edit(Op.KEEP, "a", "a"),))  # leaves "bc" unconsumed


def test_memoized_deep_recursion_restores_limit():
    before = sys.getrecursionlimit()
    a, b = "a" * 800, "b" * 800
    assert memoized(a, b).distance == 800
    assert sys.getrecursionlimit() == before
