"""Draw a graph and a route on a character canvas.

Rendering is a pure function from ``(graph, result, options)`` to a string, so
it is trivially testable and the CLI decides whether to print it. Coloured
output is opt-in; the plain-text form is still fully readable (route cells use
a different glyph from ordinary roads).
"""

from __future__ import annotations

from dataclasses import dataclass
from enum import Enum
from itertools import pairwise

from routeplanner.graph import Graph
from routeplanner.result import PathResult


class Style(Enum):
    BLANK = ""
    ROAD = "\033[2m"  # dim
    ROUTE = "\033[1;33m"  # bold yellow
    NODE = "\033[36m"  # cyan
    EXPLORED = "\033[35m"  # magenta: settled but not on the route
    ENDPOINT = "\033[1;32m"  # bold green


RESET = "\033[0m"
ROUTE_GLYPH = "#"


@dataclass(frozen=True)
class RenderOptions:
    width: int = 64
    color: bool = False
    show_explored: bool = True

    def __post_init__(self) -> None:
        if self.width < 16:
            raise ValueError("canvas width must be at least 16 columns")


class Canvas:
    def __init__(self, width: int, height: int) -> None:
        self.width, self.height = width, height
        self._cells = [[(" ", Style.BLANK) for _ in range(width)] for _ in range(height)]

    def put(self, col: int, row: int, char: str, style: Style) -> None:
        if 0 <= col < self.width and 0 <= row < self.height:
            self._cells[row][col] = (char, style)

    def text(self, col: int, row: int, text: str, style: Style) -> None:
        for offset, char in enumerate(text):
            self.put(col + offset, row, char, style)

    def line(self, a: tuple[int, int], b: tuple[int, int], char: str, style: Style) -> None:
        """Bresenham's line algorithm: integer-only rasterisation of a segment."""
        (x0, y0), (x1, y1) = a, b
        dx, dy = abs(x1 - x0), -abs(y1 - y0)
        sx, sy = (1 if x0 < x1 else -1), (1 if y0 < y1 else -1)
        err = dx + dy
        while True:
            self.put(x0, y0, char, style)
            if (x0, y0) == (x1, y1):
                return
            e2 = 2 * err
            if e2 >= dy:
                err += dy
                x0 += sx
            if e2 <= dx:
                err += dx
                y0 += sy

    def render(self, color: bool) -> str:
        lines = []
        for row in self._cells:
            if color:
                parts = [f"{s.value}{c}{RESET}" if s.value else c for c, s in row]
            else:
                parts = [c for c, _ in row]
            lines.append("".join(parts).rstrip())
        return "\n".join(lines)


def _road_glyph(a: tuple[int, int], b: tuple[int, int]) -> str:
    dx, dy = b[0] - a[0], b[1] - a[1]
    if abs(dy) * 3 < abs(dx):
        return "-"
    if abs(dx) < abs(dy):
        return "|"
    return "\\" if (dx > 0) == (dy > 0) else "/"


def render(
    graph: Graph, result: PathResult | None = None, options: RenderOptions | None = None
) -> str:
    """Return the map (and optional route) as a multi-line string."""
    opts = options or RenderOptions()
    nodes = list(graph.nodes())
    if not nodes:
        return ""
    label_width = max(len(n.id) for n in nodes)
    min_x, max_x = min(n.x for n in nodes), max(n.x for n in nodes)
    min_y, max_y = min(n.y for n in nodes), max(n.y for n in nodes)
    span_x, span_y = (max_x - min_x) or 1.0, (max_y - min_y) or 1.0
    usable = opts.width - label_width
    scale_x = usable / span_x
    # Terminal cells are roughly twice as tall as wide, so halve the y scale to
    # keep the map's proportions.
    scale_y = scale_x / 2
    height = round(span_y * scale_y) + 1

    def cell(node_id: str) -> tuple[int, int]:
        n = graph.node(node_id)
        # Flip y so that larger y is "north" (up), as on a map.
        return round((n.x - min_x) * scale_x), round((max_y - n.y) * scale_y)

    canvas = Canvas(opts.width, height)
    drawn: set[frozenset[str]] = set()
    for edge in graph.edges():
        key = frozenset((edge.source, edge.target))
        if key in drawn:
            continue
        drawn.add(key)
        a, b = cell(edge.source), cell(edge.target)
        canvas.line(a, b, _road_glyph(a, b), Style.ROAD)

    route = result.path if result and result.found else ()
    for u, v in pairwise(route):
        canvas.line(cell(u), cell(v), ROUTE_GLYPH, Style.ROUTE)

    explored = set(result.explored) if result and opts.show_explored else set()
    on_route = set(route)
    endpoints = {route[0], route[-1]} if route else set()
    for n in nodes:
        if n.id in endpoints:
            style = Style.ENDPOINT
        elif n.id in on_route:
            style = Style.ROUTE
        elif n.id in explored:
            style = Style.EXPLORED
        else:
            style = Style.NODE
        col, row = cell(n.id)
        canvas.text(col, row, n.id, style)

    return canvas.render(opts.color)


def describe(graph: Graph, result: PathResult) -> str:
    """Turn-by-turn directions with street names and running cost."""
    if not result.found:
        return f"No route from {result.source} to {result.target}."
    lines = [f"Route {graph.node(result.source).label} -> {graph.node(result.target).label}"]
    total = 0.0
    for step, (u, v) in enumerate(pairwise(result.path), start=1):
        edge = graph.edge(u, v)
        total += edge.weight
        street = f" via {edge.name}" if edge.name else ""
        lines.append(f"  {step:>2}. {u} -> {v}{street}  ({edge.weight:+g}, total {total:g})")
    lines.append(f"Total cost {result.cost:g} over {result.hops} hops.")
    return "\n".join(lines)
