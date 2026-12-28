import json

import pytest

from crawler.cli import build_parser, config_from_args, main
from crawler.config import ConfigError, CrawlConfig


def test_config_normalizes_start_url_and_defaults_scope_to_its_origin() -> None:
    cfg = CrawlConfig(start_url="HTTP://LocalHost:8000")
    assert cfg.start_url == "http://localhost:8000/"
    assert cfg.allowed_origins == frozenset({"http://localhost:8000"})


@pytest.mark.parametrize(
    "overrides",
    [{"start_url": "not a url"}, {"max_pages": 0}, {"concurrency": 0}, {"delay": -1}, {"user_agent": " "}],
)
def test_invalid_config_is_rejected(overrides: dict[str, object]) -> None:
    kwargs: dict[str, object] = {"start_url": "http://localhost/", **overrides}
    with pytest.raises(ConfigError):
        CrawlConfig(**kwargs)  # type: ignore[arg-type]


def test_cli_maps_flags_to_config() -> None:
    args = build_parser().parse_args(
        ["crawl", "http://localhost:8000", "--max-pages", "7", "--per-host", "1", "--allow", "http://127.0.0.1:9000/x"]
    )
    cfg = config_from_args(args.url, args)
    assert cfg.max_pages == 7 and cfg.per_host_concurrency == 1
    assert cfg.allowed_origins == frozenset({"http://localhost:8000", "http://127.0.0.1:9000"})


def test_cli_rejects_bad_url(capsys: pytest.CaptureFixture[str]) -> None:
    assert main(["crawl", "ftp://nope"]) == 2
    assert "not an absolute http URL" in capsys.readouterr().err


def test_demo_command_prints_json_report(capsys: pytest.CaptureFixture[str]) -> None:
    exit_code = main(["demo", "--json"])
    report = json.loads(capsys.readouterr().out)
    assert exit_code == 1  # the demo site deliberately contains a broken link
    assert report["status_counts"] == {"200": 12, "301": 1, "404": 1}
    assert len(report["blocked_by_robots"]) == 1
