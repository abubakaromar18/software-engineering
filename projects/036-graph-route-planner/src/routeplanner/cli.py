"""Command-line interface.

    routeplanner nodes   [--map M]
    routeplanner route   FROM TO [--map M] [--algo A] [--width W] [--color|--no-color]
    routeplanner compare FROM TO [--map M]

``--map`` takes a bundled map name (riverton, rebates) or a path to a JSON file.
Exit codes: 0 success, 1 no route exists, 2 bad input (unknown node, bad map,
algorithm cannot handle the graph).
"""

from __future__ import annotations

import argparse
import math
import sys
from collections.abc import Sequence

from routeplanner import ALGORITHMS, BUNDLED_MAPS
from routeplanner.graph import Graph, GraphError
from routeplanner.loader import load_map
from routeplanner.render import RenderOptions, describe, render

EXIT_OK, EXIT_NO_ROUTE, EXIT_BAD_INPUT = 0, 1, 2


def _parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="routeplanner", description="Shortest paths on a city graph, drawn in the terminal."
    )
    common = argparse.ArgumentParser(add_help=False)
    common.add_argument(
        "--map", default="riverton", help=f"bundled map ({', '.join(BUNDLED_MAPS)}) or JSON path"
    )
    sub = parser.add_subparsers(dest="command", required=True)

    sub.add_parser("nodes", parents=[common], help="list intersections")

    route = sub.add_parser("route", parents=[common], help="plan and draw one route")
    route.add_argument("source")
    route.add_argument("target")
    route.add_argument("--algo", choices=sorted(ALGORITHMS), default="astar")
    route.add_argument("--width", type=int, default=64, help="canvas width in columns")
    route.add_argument(
        "--color",
        action=argparse.BooleanOptionalAction,
        default=None,
        help="ANSI colours (default: on when stdout is a terminal)",
    )
    route.add_argument("--no-map", action="store_true", help="print directions only")

    compare = sub.add_parser("compare", parents=[common], help="run every algorithm and compare")
    compare.add_argument("source")
    compare.add_argument("target")
    return parser


def _cmd_nodes(graph: Graph) -> int:
    print(f"{graph.name or 'map'}: {len(graph)} nodes, {graph.edge_count} directed edges")
    for node in sorted(graph.nodes(), key=lambda n: n.id):
        degree = len(graph.neighbors(node.id))
        print(f"  {node.id:<6} {node.label:<16} ({node.x:g}, {node.y:g})  out-degree {degree}")
    return EXIT_OK


def _cmd_route(graph: Graph, args: argparse.Namespace) -> int:
    result = ALGORITHMS[args.algo](graph, args.source, args.target)
    if not args.no_map:
        color = sys.stdout.isatty() if args.color is None else args.color
        print(render(graph, result, RenderOptions(width=args.width, color=color)))
        print()
    print(describe(graph, result))
    print(f"[{result.algorithm}] work: {result.expanded}, nodes explored: {len(result.explored)}")
    return EXIT_OK if result.found else EXIT_NO_ROUTE


def _cmd_compare(graph: Graph, args: argparse.Namespace) -> int:
    rows = [("algorithm", "cost", "hops", "work", "path")]
    found = False
    for name, algorithm in ALGORITHMS.items():
        try:
            r = algorithm(graph, args.source, args.target)
        except GraphError as exc:
            if args.source not in graph or args.target not in graph:
                raise
            rows.append((name, "-", "-", "-", f"n/a: {exc}"))
            continue
        found = found or r.found
        cost = "inf" if math.isinf(r.cost) else f"{r.cost:g}"
        rows.append((name, cost, str(r.hops), str(r.expanded), " > ".join(r.path) or "(none)"))
    widths = [max(len(row[i]) for row in rows) for i in range(4)]
    for row in rows:
        print("  ".join(cell.ljust(w) for cell, w in zip(row, widths)) + "  " + row[4])
    print("work = nodes settled (dijkstra, astar) or edge relaxations (bellman-ford)")
    return EXIT_OK if found else EXIT_NO_ROUTE


def main(argv: Sequence[str] | None = None) -> int:
    args = _parser().parse_args(argv)
    try:
        graph = load_map(args.map)
        if args.command == "nodes":
            return _cmd_nodes(graph)
        if args.command == "route":
            return _cmd_route(graph, args)
        return _cmd_compare(graph, args)
    except (GraphError, ValueError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return EXIT_BAD_INPUT
