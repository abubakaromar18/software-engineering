"""Load city maps from JSON.

Format::

    {
      "name": "Riverton",
      "nodes": [{"id": "A", "name": "Harbor", "x": 0, "y": 0}, ...],
      "edges": [{"from": "A", "to": "B", "weight": 1.4, "name": "Dock Rd", "oneway": false}, ...]
    }

Validation happens here, at the boundary, so the algorithms can trust the graph.
"""

from __future__ import annotations

import json
from importlib import resources
from pathlib import Path
from typing import Any

from routeplanner.graph import Graph, GraphError

BUNDLED_MAPS = ("riverton", "rebates")


class MapFormatError(GraphError):
    """The map file is not valid JSON or does not follow the schema."""


def load_map(source: str | Path) -> Graph:
    """Load a bundled map by name (see :data:`BUNDLED_MAPS`) or a JSON file by path."""
    if isinstance(source, str) and source in BUNDLED_MAPS:
        text = resources.files("routeplanner.data").joinpath(f"{source}.json").read_text("utf-8")
        origin = f"bundled map {source!r}"
    else:
        path = Path(source)
        try:
            text = path.read_text("utf-8")
        except OSError as exc:
            raise MapFormatError(f"cannot read map {path}: {exc.strerror}") from exc
        origin = str(path)
    try:
        data = json.loads(text)
    except json.JSONDecodeError as exc:
        raise MapFormatError(f"{origin}: invalid JSON ({exc.msg} at line {exc.lineno})") from exc
    return graph_from_dict(data, origin)


def graph_from_dict(data: Any, origin: str = "map") -> Graph:
    if not isinstance(data, dict):
        raise MapFormatError(f"{origin}: top level must be an object")
    graph = Graph(str(data.get("name", "")))
    try:
        for i, raw in enumerate(_list(data, "nodes", origin)):
            graph.add_node(
                _field(raw, "id", str, origin, f"nodes[{i}]"),
                _number(raw, "x", origin, f"nodes[{i}]"),
                _number(raw, "y", origin, f"nodes[{i}]"),
                str(raw.get("name", "")),
            )
        for i, raw in enumerate(_list(data, "edges", origin)):
            where = f"edges[{i}]"
            graph.add_edge(
                _field(raw, "from", str, origin, where),
                _field(raw, "to", str, origin, where),
                _number(raw, "weight", origin, where),
                name=str(raw.get("name", "")),
                bidirectional=not bool(raw.get("oneway", False)),
            )
    except MapFormatError:
        raise
    except GraphError as exc:
        raise MapFormatError(f"{origin}: {exc}") from exc
    return graph


def _list(data: dict[str, Any], key: str, origin: str) -> list[dict[str, Any]]:
    value = data.get(key)
    if not isinstance(value, list) or not all(isinstance(v, dict) for v in value):
        raise MapFormatError(f"{origin}: {key!r} must be a list of objects")
    return value


def _field(raw: dict[str, Any], key: str, kind: type, origin: str, where: str) -> Any:
    value = raw.get(key)
    if not isinstance(value, kind):
        raise MapFormatError(f"{origin}: {where}.{key} must be a {kind.__name__}")
    return value


def _number(raw: dict[str, Any], key: str, origin: str, where: str) -> float:
    value = raw.get(key)
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        raise MapFormatError(f"{origin}: {where}.{key} must be a number")
    return float(value)
