from __future__ import annotations

import sqlite3
from collections.abc import Callable, Iterator
from datetime import UTC, datetime
from pathlib import Path

import pytest

from schema_migrate.loader import load_migrations
from schema_migrate.migrator import Migrator

EXAMPLES = Path(__file__).resolve().parent.parent / "examples" / "migrations"
FIXED_TIME = datetime(2026, 1, 2, 3, 4, 5, tzinfo=UTC)


@pytest.fixture
def conn() -> Iterator[sqlite3.Connection]:
    connection = sqlite3.connect(":memory:", isolation_level=None)
    connection.execute("PRAGMA foreign_keys = ON")
    yield connection
    connection.close()


@pytest.fixture
def write_migrations(tmp_path: Path) -> Callable[[dict[str, str]], Path]:
    """Write ``{filename: sql}`` into a fresh migrations directory."""
    directory = tmp_path / "migrations"
    directory.mkdir()

    def write(files: dict[str, str]) -> Path:
        for name, sql in files.items():
            (directory / name).write_text(sql, encoding="utf-8")
        return directory

    return write


@pytest.fixture
def make_migrator(conn: sqlite3.Connection) -> Callable[..., Migrator]:
    def make(directory: Path = EXAMPLES, **kwargs: object) -> Migrator:
        return Migrator(conn, load_migrations(directory), clock=lambda: FIXED_TIME, **kwargs)

    return make


def tables(conn: sqlite3.Connection) -> set[str]:
    rows = conn.execute("SELECT name FROM sqlite_master WHERE type = 'table'").fetchall()
    return {r[0] for r in rows}


def columns(conn: sqlite3.Connection, table: str) -> list[str]:
    return [r[1] for r in conn.execute(f"PRAGMA table_info({table})")]
