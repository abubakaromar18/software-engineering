import random

import pytest
from oracles import lis_brute

from dpbench.problems.lis import memoized, patience, tabulated

SOLVERS = [memoized, tabulated, patience]


def _is_valid_subsequence(sub, seq):
    it = iter(seq)
    return all(x in it for x in sub) and all(a < b for a, b in zip(sub, sub[1:]))


@pytest.mark.parametrize("solve", SOLVERS)
@pytest.mark.parametrize(
    "seq,expected",
    [
        ([10, 9, 2, 5, 3, 7, 101, 18], 4),
        ([0, 1, 0, 3, 2, 3], 4),
        ([7, 7, 7, 7], 1),  # strictly increasing: duplicates don't extend
        ([], 0),
        ([42], 1),
        ([5, 4, 3, 2, 1], 1),
        (list(range(50)), 50),
    ],
)
def test_known_lengths(solve, seq, expected):
    res = solve(seq)
    assert res.length == expected
    assert len(res.subsequence) == expected
    assert _is_valid_subsequence(res.subsequence, seq)


@pytest.mark.parametrize("seed", range(40))
def test_matches_brute_force(seed):
    rng = random.Random(seed)
    seq = [rng.randint(0, 6) for _ in range(rng.randint(0, 11))]
    expected = lis_brute(seq)
    for solve in SOLVERS:
        res = solve(seq)
        assert res.length == expected
        assert _is_valid_subsequence(res.subsequence, seq)


def test_memoized_handles_long_input():
    seq = list(range(2500))
    assert memoized(seq).length == 2500
