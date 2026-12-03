"""Command-line interface.

    dpbench list
    dpbench solve knapsack --capacity 10 5:10 4:40 6:30 3:50
    dpbench solve edit-distance kitten sitting
    dpbench solve lis 3 1 4 1 5 9 2 6
    dpbench compare lis --sizes 100 400 1600 --repeats 3
"""

from __future__ import annotations

import argparse
import sys
from typing import Sequence

from dpbench.problems import edit_distance, knapsack, lis
from dpbench.registry import PROBLEMS, get_problem
from dpbench.report import render_comparison, render_solvers
from dpbench.timing import DisagreementError, benchmark


def _parse_item(text: str) -> knapsack.Item:
    try:
        weight, value = (int(part) for part in text.split(":"))
    except ValueError:
        raise argparse.ArgumentTypeError(f"expected WEIGHT:VALUE, got {text!r}") from None
    return knapsack.Item(weight, value)


def _build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(prog="dpbench", description=__doc__.split("\n")[0])
    sub = parser.add_subparsers(dest="command", required=True)

    sub.add_parser("list", help="show problems and their solver variants")

    solve = sub.add_parser("solve", help="solve one instance and show the reconstructed answer")
    solve_sub = solve.add_subparsers(dest="problem", required=True)
    ks = solve_sub.add_parser("knapsack")
    ks.add_argument("--capacity", type=int, required=True)
    ks.add_argument("items", nargs="+", type=_parse_item, metavar="WEIGHT:VALUE")
    ed = solve_sub.add_parser("edit-distance")
    ed.add_argument("source")
    ed.add_argument("target")
    ls = solve_sub.add_parser("lis")
    ls.add_argument("numbers", nargs="+", type=int)

    cmp_ = sub.add_parser("compare", help="time all solvers of a problem across input sizes")
    cmp_.add_argument("problem", choices=sorted(PROBLEMS))
    cmp_.add_argument("--sizes", type=int, nargs="+", default=[50, 100, 200, 400])
    cmp_.add_argument("--repeats", type=int, default=3)
    cmp_.add_argument("--seed", type=int, default=0)
    cmp_.add_argument("--solvers", nargs="+", help="subset of solvers to run (default: all)")
    return parser


def _solve(args: argparse.Namespace) -> str:
    if args.problem == "knapsack":
        res = knapsack.tabulated(args.items, args.capacity)
        chosen = ", ".join(f"#{i} ({args.items[i].weight}:{args.items[i].value})" for i in res.chosen)
        weight = sum(args.items[i].weight for i in res.chosen)
        return f"best value {res.value} using weight {weight}/{args.capacity}\nitems: {chosen or 'none'}"
    if args.problem == "edit-distance":
        res = edit_distance.tabulated(args.source, args.target)
        steps = [
            f"  {e.op.value:<10} {e.source or '-'} -> {e.target or '-'}"
            for e in res.script
            if e.op is not edit_distance.Op.KEEP
        ]
        return "\n".join([f"distance {res.distance}", *steps])
    res = lis.patience(args.numbers)
    return f"length {res.length}: {' '.join(map(str, res.subsequence))}"


def main(argv: Sequence[str] | None = None) -> int:
    args = _build_parser().parse_args(argv)
    try:
        if args.command == "list":
            print("\n\n".join(render_solvers(p) for p in PROBLEMS.values()))
        elif args.command == "solve":
            print(_solve(args))
        else:
            problem = get_problem(args.problem)
            results = benchmark(problem, args.sizes, args.repeats, args.seed, args.solvers)
            print(render_comparison(problem, results))
    except (ValueError, KeyError, DisagreementError) as exc:
        # KeyError's str() adds quotes, so print the raw message instead.
        print(f"error: {exc.args[0] if exc.args else exc}", file=sys.stderr)
        return 1
    return 0
