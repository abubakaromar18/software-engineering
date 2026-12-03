import itertools
import sys
from dataclasses import replace

import pytest

from dpbench.cli import main
from dpbench.problems.lis import LisResult
from dpbench.recursion import recursion_depth
from dpbench.registry import PROBLEMS, Solver, get_problem
from dpbench.report import render_comparison
from dpbench.timing import DisagreementError, benchmark, time_call


def fake_clock(step=0.001):
    """Deterministic clock: every reading advances by ``step`` seconds."""
    counter = itertools.count()
    return lambda: next(counter) * step


def test_time_call_uses_injected_clock():
    result, durations = time_call(lambda x: x * 2, (21,), repeats=3, clock=fake_clock(0.5))
    assert result == 42
    assert durations == [0.5, 0.5, 0.5]


def test_time_call_rejects_zero_repeats():
    with pytest.raises(ValueError):
        time_call(lambda: None, (), repeats=0)


@pytest.mark.parametrize("name", sorted(PROBLEMS))
def test_benchmark_all_solvers_agree(name):
    problem = get_problem(name)
    results = benchmark(problem, sizes=[0, 5, 30], repeats=1, seed=7)
    assert len(results) == 3 * len(problem.solvers)
    assert {m.solver for m in results} == set(problem.solvers)


def test_benchmark_is_reproducible():
    problem = get_problem("knapsack")
    a = [m.answer for m in benchmark(problem, [20, 40], repeats=1, seed=3)]
    b = [m.answer for m in benchmark(problem, [20, 40], repeats=1, seed=3)]
    assert a == b


def test_benchmark_detects_disagreement():
    problem = get_problem("lis")
    off_by_one = lambda seq: LisResult(len(seq) + 1, ())  # noqa: E731 - always wrong
    broken = Solver("broken", off_by_one, "x", "x", "x")
    bad = replace(problem, solvers={**problem.solvers, "broken": broken})
    with pytest.raises(DisagreementError, match="disagree"):
        benchmark(bad, [50], repeats=1)


def test_benchmark_rejects_unknown_solver():
    with pytest.raises(KeyError):
        benchmark(get_problem("lis"), [10], solvers=["nope"])


def test_unknown_problem_message():
    with pytest.raises(KeyError, match="choose from"):
        get_problem("tsp")


def test_render_comparison_marks_fastest():
    problem = get_problem("lis")
    results = benchmark(problem, [10], repeats=1, clock=fake_clock())
    text = render_comparison(problem, results)
    assert "size" in text and "fastest" in text
    for solver in problem.solvers:
        assert f"{solver} (ms)" in text


def test_recursion_depth_restores_limit():
    before = sys.getrecursionlimit()
    with recursion_depth(10_000):
        assert sys.getrecursionlimit() > before
    assert sys.getrecursionlimit() == before
    with pytest.raises(ValueError):
        with recursion_depth(-1):
            pass


def test_cli_solve_commands(capsys):
    assert main(["solve", "knapsack", "--capacity", "10", "5:10", "4:40", "6:30", "3:50"]) == 0
    assert "best value 90" in capsys.readouterr().out
    assert main(["solve", "edit-distance", "kitten", "sitting"]) == 0
    out = capsys.readouterr().out
    assert "distance 3" in out and "substitute" in out and "insert" in out
    assert main(["solve", "lis", "10", "9", "2", "5", "3", "7", "101", "18"]) == 0
    assert "length 4" in capsys.readouterr().out


def test_cli_list_and_compare(capsys):
    assert main(["list"]) == 0
    out = capsys.readouterr().out
    assert "patience" in out and "O(n log n)" in out
    assert main(["compare", "edit-distance", "--sizes", "10", "20", "--repeats", "1"]) == 0
    assert "two-row (ms)" in capsys.readouterr().out


def test_cli_reports_errors(capsys):
    assert main(["solve", "knapsack", "--capacity", "-1", "1:1"]) == 1
    assert "error:" in capsys.readouterr().err
    assert main(["compare", "lis", "--solvers", "nope"]) == 1
    assert "unknown solver" in capsys.readouterr().err
    with pytest.raises(SystemExit):
        main(["solve", "knapsack", "--capacity", "5", "bad"])
