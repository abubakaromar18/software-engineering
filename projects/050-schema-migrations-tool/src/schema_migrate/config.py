"""Configuration: command-line flags override environment variables, which
override defaults. Kept separate from the CLI so it can be tested without
argparse and reused by anything embedding the migrator."""

from __future__ import annotations

import os
import sqlite3
from collections.abc import Mapping
from dataclasses import dataclass
from pathlib import Path

from schema_migrate.errors import ConfigError
from schema_migrate.history import IDENTIFIER_RE

ENV_DATABASE = "SCHEMA_MIGRATE_DATABASE"
ENV_DIR = "SCHEMA_MIGRATE_DIR"
ENV_TABLE = "SCHEMA_MIGRATE_TABLE"

DEFAULT_DIR = "migrations"
DEFAULT_TABLE = "schema_migrations"
BUSY_TIMEOUT_MS = 5_000


@dataclass(frozen=True)
class Config:
    database: str
    migrations_dir: Path
    table: str = DEFAULT_TABLE

    @classmethod
    def resolve(
        cls,
        *,
        database: str | None,
        migrations_dir: str | None,
        table: str | None,
        env: Mapping[str, str] | None = None,
    ) -> Config:
        env = os.environ if env is None else env
        db = database or env.get(ENV_DATABASE)
        if not db:
            raise ConfigError(f"no database given: pass --database or set {ENV_DATABASE}")
        directory = resolve_migrations_dir(migrations_dir, env)
        table_name = table or env.get(ENV_TABLE) or DEFAULT_TABLE
        if not IDENTIFIER_RE.match(table_name):
            raise ConfigError(f"invalid history table name: {table_name!r}")
        return cls(database=db, migrations_dir=directory, table=table_name)


def resolve_migrations_dir(
    migrations_dir: str | None, env: Mapping[str, str] | None = None
) -> Path:
    env = os.environ if env is None else env
    return Path(migrations_dir or env.get(ENV_DIR) or DEFAULT_DIR)


def connect(database: str) -> sqlite3.Connection:
    """Open a connection configured the way the migrator needs.

    * ``isolation_level=None`` hands transaction control to the migrator.
    * ``foreign_keys`` is off by default in SQLite; migrations that declare
      foreign keys should have them enforced.
    * ``busy_timeout`` makes a concurrent migrator wait for the write lock
      instead of failing instantly.
    """
    try:
        conn = sqlite3.connect(database, isolation_level=None)
    except sqlite3.Error as exc:
        raise ConfigError(f"cannot open database {database!r}: {exc}") from exc
    conn.execute("PRAGMA foreign_keys = ON")
    conn.execute(f"PRAGMA busy_timeout = {BUSY_TIMEOUT_MS}")
    return conn
