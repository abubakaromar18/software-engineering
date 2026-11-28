import json

import pytest

from routeplanner import BUNDLED_MAPS, MapFormatError, dijkstra, load_map
from routeplanner.cli import EXIT_BAD_INPUT, EXIT_NO_ROUTE, EXIT_OK, main
from routeplanner.render import ROUTE_GLYPH, RenderOptions, describe, render


@pytest.mark.parametrize("name", BUNDLED_MAPS)
def test_bundled_maps_load(name):
    g = load_map(name)
    assert len(g) > 0 and g.edge_count > 0


def test_load_from_path(tmp_path):
    path = tmp_path / "m.json"
    path.write_text(
        json.dumps(
            {
                "name": "tiny",
                "nodes": [{"id": "a", "x": 0, "y": 0}, {"id": "b", "x": 1, "y": 0}],
                "edges": [{"from": "a", "to": "b", "weight": 1, "oneway": True}],
            }
        )
    )
    g = load_map(path)
    assert g.name == "tiny" and g.edge_count == 1


@pytest.mark.parametrize(
    "payload, message",
    [
        ("[]", "top level"),
        ("{not json", "invalid JSON"),
        (json.dumps({"nodes": {}, "edges": []}), "'nodes' must be a list"),
        (json.dumps({"nodes": [{"id": 1, "x": 0, "y": 0}], "edges": []}), "nodes[0].id"),
        (json.dumps({"nodes": [{"id": "a", "x": True, "y": 0}], "edges": []}), "nodes[0].x"),
        (
            json.dumps(
                {
                    "nodes": [{"id": "a", "x": 0, "y": 0}],
                    "edges": [{"from": "a", "to": "b", "weight": 1}],
                }
            ),
            "unknown node 'b'",
        ),
    ],
)
def test_malformed_maps_are_reported_clearly(tmp_path, payload, message):
    path = tmp_path / "bad.json"
    path.write_text(payload)
    with pytest.raises(MapFormatError, match=message.replace("[", r"\[").replace("]", r"\]")):
        load_map(path)


def test_missing_file(tmp_path):
    with pytest.raises(MapFormatError, match="cannot read"):
        load_map(tmp_path / "nope.json")


def test_render_draws_every_node_and_the_route(riverton):
    result = dijkstra(riverton, "HB", "HL")
    art = render(riverton, result, RenderOptions(width=60))
    for node in riverton.nodes():
        assert node.id in art
    assert ROUTE_GLYPH in art
    assert all(len(line) <= 60 for line in art.splitlines())
    assert "\033[" not in art


def test_render_without_route_has_no_route_glyph(riverton):
    assert ROUTE_GLYPH not in render(riverton)


def test_render_places_extremes_on_canvas_edges(diamond):
    lines = render(diamond, options=RenderOptions(width=20)).splitlines()
    assert lines[0].strip().startswith("Z")  # highest y is drawn at the top
    assert lines[-1].rstrip().endswith("B")  # lowest y is drawn on the bottom row
    assert any(line.startswith("S") for line in lines)  # smallest x is the left edge


def test_colour_output_uses_ansi(riverton):
    art = render(riverton, dijkstra(riverton, "HB", "HL"), RenderOptions(color=True))
    assert "\033[1;32m" in art  # endpoints highlighted


def test_render_rejects_tiny_canvas():
    with pytest.raises(ValueError):
        RenderOptions(width=5)


def test_describe_lists_streets(riverton):
    text = describe(riverton, dijkstra(riverton, "HB", "HL"))
    assert "Express Hwy" in text and "Total cost 22.21" in text


def test_describe_no_route(diamond):
    assert "No route" in describe(diamond, dijkstra(diamond, "S", "Z"))


def test_cli_route(capsys):
    assert main(["route", "HB", "HL", "--no-color"]) == EXIT_OK
    out = capsys.readouterr().out
    assert "Route Harbor -> Hillside" in out and "[astar]" in out


def test_cli_compare_shows_all_algorithms(capsys):
    assert main(["compare", "DEPOT", "HQ", "--map", "rebates"]) == EXIT_OK
    out = capsys.readouterr().out
    assert "bellman-ford" in out and "n/a: dijkstra requires" in out


def test_cli_nodes(capsys):
    assert main(["nodes"]) == EXIT_OK
    assert "Harbor" in capsys.readouterr().out


def test_cli_errors(capsys, tmp_path):
    assert main(["route", "HB", "XX"]) == EXIT_BAD_INPUT
    assert "unknown node 'XX'" in capsys.readouterr().err
    assert main(["compare", "HB", "XX"]) == EXIT_BAD_INPUT
    assert (
        main(["route", "DEPOT", "HQ", "--map", "rebates", "--algo", "dijkstra"]) == EXIT_BAD_INPUT
    )
    assert main(["route", "HB", "HL", "--width", "4"]) == EXIT_BAD_INPUT


def test_cli_no_route_exit_code(tmp_path, capsys):
    path = tmp_path / "m.json"
    path.write_text(
        json.dumps(
            {
                "nodes": [{"id": "a", "x": 0, "y": 0}, {"id": "b", "x": 1, "y": 1}],
                "edges": [],
            }
        )
    )
    assert main(["route", "a", "b", "--map", str(path), "--no-map"]) == EXIT_NO_ROUTE
    assert main(["compare", "a", "b", "--map", str(path)]) == EXIT_NO_ROUTE
