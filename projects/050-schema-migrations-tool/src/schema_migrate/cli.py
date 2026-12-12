"""Command-line interface.

Commands::

    status                      show every migration and its state
    up [--to N] [--dry-run]     apply pending migrations
    down (--steps N | --to N)   roll back (--to 0 rolls back everything)
    validate                    exit 1 if history and files disagree
    repair                      accept edited checksums without re-running SQL
    new NAME                    scaffold the next NNNN_name.up/down.sql pair

Exit codes: 0 success, 1 validation found problems, 2 error.
"""

from __future__ import annotations

import argparse
import sys
from collections.abc import Sequence
from contextlib import closing
from typing import TextIO

from schema_migrate import __version__
from schema_migrate.config import Config, connect, resolve_migrations_dir
from schema_migrate.errors import MigrationError, ValidationError
from schema_migrate.loader import load_migrations, scaffold
from schema_migrate.migrator import Migrator
from schema_migrate.models import Direction, Step

EXIT_OK, EXIT_INVALID, EXIT_ERROR = 0, 1, 2


def build_parser() -> argparse.ArgumentParser:
    parser = argparse.ArgumentParser(
        prog="schema-migrate",
        description="Versioned up/down SQL migrations for SQLite.",
    )
    parser.add_argument("--version", action="version", version=f"%(prog)s {__version__}")
    parser.add_argument(
        "-d", "--database", help="SQLite database file (env SCHEMA_MIGRATE_DATABASE)"
    )
    parser.add_argument("-m", "--migrations", help="migrations directory (default: ./migrations)")
    parser.add_argument("--table", help="history table name (default: schema_migrations)")

    sub = parser.add_subparsers(dest="command", required=True)
    sub.add_parser("status", help="show migration states")

    up = sub.add_parser("up", help="apply pending migrations")
    up.add_argument("--to", type=int, dest="target", help="stop after this version")
    up.add_argument("--dry-run", action="store_true", help="print the plan, change nothing")
    up.add_argument("--atomic", action="store_true", help="run the whole plan in one transaction")
    up.add_argument(
        "--allow-out-of-order",
        action="store_true",
        help="apply pending migrations older than the current version",
    )

    down = sub.add_parser("down", help="roll back applied migrations")
    group = down.add_mutually_exclusive_group(required=True)
    group.add_argument("--steps", type=int, help="number of migrations to roll back")
    group.add_argument(
        "--to",
        type=int,
        dest="target",
        help="roll back until this version is the newest applied (0 = all)",
    )
    down.add_argument("--dry-run", action="store_true", help="print the plan, change nothing")
    down.add_argument("--atomic", action="store_true", help="run the whole plan in one transaction")

    sub.add_parser("validate", help="check applied checksums against files")
    sub.add_parser("repair", help="accept current checksums of edited, already-applied migrations")

    new = sub.add_parser("new", help="create the next migration file pair")
    new.add_argument("name", help="short description, e.g. 'add users email index'")
    return parser


def main(argv: Sequence[str] | None = None, out: TextIO | None = None) -> int:
    out = out or sys.stdout
    args = build_parser().parse_args(argv)
    try:
        return _dispatch(args, out)
    except ValidationError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return EXIT_INVALID
    except MigrationError as exc:
        print(f"error: {exc}", file=sys.stderr)
        return EXIT_ERROR


def _dispatch(args: argparse.Namespace, out: TextIO) -> int:
    if args.command == "new":
        # Scaffolding touches only files, so it doesn't need a database.
        config_dir = resolve_migrations_dir(args.migrations)
        existing = load_migrations(config_dir) if config_dir.is_dir() else []
        up_path, down_path = scaffold(config_dir, args.name, existing)
        print(f"created {up_path}\ncreated {down_path}", file=out)
        return EXIT_OK

    config = Config.resolve(
        database=args.database, migrations_dir=args.migrations, table=args.table
    )
    migrations = load_migrations(config.migrations_dir)
    with closing(connect(config.database)) as conn:
        migrator = Migrator(
            conn,
            migrations,
            table=config.table,
            allow_out_of_order=getattr(args, "allow_out_of_order", False),
        )
        return COMMANDS[args.command](migrator, args, out)


def _status(migrator: Migrator, _args: argparse.Namespace, out: TextIO) -> int:
    rows = migrator.status()
    if not rows:
        print("no migrations found", file=out)
        return EXIT_OK
    width = max(len(f"{r.version:04d}_{r.name}") for r in rows)
    for row in rows:
        label = f"{row.version:04d}_{row.name}"
        when = row.applied_at.strftime("%Y-%m-%d %H:%M:%S") if row.applied_at else ""
        print(f"{label:<{width}}  {row.state.value:<12}  {when}".rstrip(), file=out)
    print(f"current version: {migrator.current_version()}", file=out)
    return EXIT_OK


def _up(migrator: Migrator, args: argparse.Namespace, out: TextIO) -> int:
    return _run(migrator, migrator.plan_up(args.target), args, out)


def _down(migrator: Migrator, args: argparse.Namespace, out: TextIO) -> int:
    return _run(migrator, migrator.plan_down(steps=args.steps, target=args.target), args, out)


def _run(migrator: Migrator, plan: list[Step], args: argparse.Namespace, out: TextIO) -> int:
    if not plan:
        print(f"nothing to do (current version: {migrator.current_version()})", file=out)
        return EXIT_OK
    if args.dry_run:
        print("plan (dry run, nothing executed):", file=out)
        for step in plan:
            print(f"  {_arrow(step)} {step.migration.label}", file=out)
        return EXIT_OK
    result = migrator.apply(plan, atomic=args.atomic)
    for step, ms in zip(result.steps, result.timings_ms, strict=True):
        print(f"{_arrow(step)} {step.migration.label} ({ms} ms)", file=out)
    print(f"current version: {migrator.current_version()}", file=out)
    return EXIT_OK


def _arrow(step: Step) -> str:
    return "↑" if step.direction is Direction.UP else "↓"


def _validate(migrator: Migrator, _args: argparse.Namespace, out: TextIO) -> int:
    migrator.validate()
    print(f"ok: {len(migrator.applied())} applied migration(s) match their files", file=out)
    return EXIT_OK


def _repair(migrator: Migrator, _args: argparse.Namespace, out: TextIO) -> int:
    fixed = migrator.repair()
    if not fixed:
        print("nothing to repair", file=out)
    for version in fixed:
        print(f"updated checksum for version {version}", file=out)
    return EXIT_OK


COMMANDS = {
    "status": _status,
    "up": _up,
    "down": _down,
    "validate": _validate,
    "repair": _repair,
}


if __name__ == "__main__":  # pragma: no cover
    raise SystemExit(main())
