"""Command-line entry point: ``crawl`` a URL, ``serve`` the demo site, or run a ``demo`` of both."""

from __future__ import annotations

import argparse
import asyncio
import json
import logging
import sys
from collections.abc import Sequence

from .config import ConfigError, CrawlConfig
from .crawler import Crawler
from .demosite import DemoSite, demo_routes
from .report import CrawlReport
from .urls import normalize, origin_of


def _add_crawl_options(parser: argparse.ArgumentParser) -> None:
    parser.add_argument("--max-pages", type=int, default=100)
    parser.add_argument("--max-depth", type=int, default=5)
    parser.add_argument("--concurrency", type=int, default=8, help="worker tasks (global)")
    parser.add_argument("--per-host", type=int, default=2, help="max in-flight requests per host")
    parser.add_argument("--delay", type=float, default=0.0, help="min seconds between requests to one host")
    parser.add_argument("--timeout", type=float, default=10.0)
    parser.add_argument("--retries", type=int, default=2)
    parser.add_argument("--allow", action="append", default=[], metavar="URL", help="extra origin to allow")
    parser.add_argument("--ignore-robots", action="store_true", help="only for sites you own")
    parser.add_argument("--json", action="store_true", help="print the report as JSON")
    parser.add_argument("-v", "--verbose", action="store_true")


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(prog="crawler", description=__doc__)
    sub = parser.add_subparsers(dest="command", required=True)

    crawl = sub.add_parser("crawl", help="crawl a site (plain http, e.g. a localhost dev server)")
    crawl.add_argument("url")
    _add_crawl_options(crawl)

    demo = sub.add_parser("demo", help="start the demo site and crawl it")
    _add_crawl_options(demo)

    serve = sub.add_parser("serve", help="serve the demo site until interrupted")
    serve.add_argument("--port", type=int, default=8000)
    serve.add_argument("--crawl-delay", type=int, default=None, help="whole seconds (robots.txt syntax)")
    return parser


def config_from_args(url: str, args: argparse.Namespace) -> CrawlConfig:
    start = normalize(url)
    if start is None:
        raise ConfigError(f"not an absolute http URL: {url!r}")
    origins = {origin_of(start)}
    for extra in args.allow:
        allowed = normalize(extra)
        if allowed is None:
            raise ConfigError(f"--allow expects an absolute http URL, got {extra!r}")
        origins.add(origin_of(allowed))
    return CrawlConfig(
        start_url=start,
        max_pages=args.max_pages,
        max_depth=args.max_depth,
        concurrency=args.concurrency,
        per_host_concurrency=args.per_host,
        delay=args.delay,
        timeout=args.timeout,
        max_retries=args.retries,
        retry_base_delay=0.2,
        respect_robots=not args.ignore_robots,
        allowed_origins=frozenset(origins),
    )


def _print(report: CrawlReport, as_json: bool) -> None:
    print(json.dumps(report.to_dict(), indent=2) if as_json else report.summary())


async def _crawl(url: str, args: argparse.Namespace) -> CrawlReport:
    return await Crawler(config_from_args(url, args)).crawl()


async def _demo(args: argparse.Namespace) -> CrawlReport:
    async with DemoSite(demo_routes()) as site:
        return await _crawl(site.url + "/", args)


async def _serve(port: int, crawl_delay: int | None) -> None:
    async with DemoSite(demo_routes(crawl_delay=crawl_delay), port=port) as site:
        print(f"Demo site on {site.url}/ (Ctrl-C to stop)", flush=True)
        await asyncio.Event().wait()


def main(argv: Sequence[str] | None = None) -> int:
    args = build_parser().parse_args(argv)
    logging.basicConfig(
        level=logging.INFO if getattr(args, "verbose", False) else logging.WARNING,
        format="%(levelname)s %(name)s: %(message)s",
    )
    try:
        if args.command == "serve":
            asyncio.run(_serve(args.port, args.crawl_delay))
            return 0
        report = asyncio.run(_demo(args) if args.command == "demo" else _crawl(args.url, args))
    except ConfigError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 2
    except KeyboardInterrupt:
        return 130
    _print(report, args.json)
    return 0 if not report.failed else 1
