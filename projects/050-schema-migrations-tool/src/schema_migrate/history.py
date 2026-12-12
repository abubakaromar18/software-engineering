"""The migration history table.

The table lives inside the database it describes, so the schema and the record
of how it got there can never drift apart, and recording a migration happens
in the *same transaction* as the migration itself: either both land or
neither does.
"""

from __future__ import annotations

import re
import sqlite3
from datetime import datetime

from schema_migrate.errors import ConfigError
from schema_migrate.models import AppliedMigration, Migration

IDENTIFIER_RE = re.compile(r"^[A-Za-z_][A-Za-z0-9_]{0,62}$")


class HistoryStore:
    """Reads and writes the history table on an open connection.

    It never commits or begins transactions itself: transaction boundaries
    belong to the migrator, which composes history writes with migration SQL.
    """

    def __init__(self, conn: sqlite3.Connection, table: str = "schema_migrations") -> None:
        # The table name is interpolated into SQL (identifiers can't be bound
        # as parameters), so it is validated against a strict pattern first.
        if not IDENTIFIER_RE.match(table):
            raise ConfigError(f"invalid history table name: {table!r}")
        self._conn = conn
        self._table = table

    @property
    def table(self) -> str:
        return self._table

    def ensure_table(self) -> None:
        self._conn.execute(
            f"""
            CREATE TABLE IF NOT EXISTS "{self._table}" (
                version      INTEGER PRIMARY KEY,
                name         TEXT    NOT NULL,
                checksum     TEXT    NOT NULL,
                applied_at   TEXT    NOT NULL,
                execution_ms INTEGER NOT NULL
            )
            """
        )

    def exists(self) -> bool:
        row = self._conn.execute(
            "SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = ?", (self._table,)
        ).fetchone()
        return row is not None

    def applied(self) -> list[AppliedMigration]:
        """All applied migrations, oldest version first. Empty if no table yet."""
        if not self.exists():
            return []
        rows = self._conn.execute(
            f'SELECT version, name, checksum, applied_at, execution_ms FROM "{self._table}" '
            "ORDER BY version"
        ).fetchall()
        return [
            AppliedMigration(
                version=row[0],
                name=row[1],
                checksum=row[2],
                applied_at=datetime.fromisoformat(row[3]),
                execution_ms=row[4],
            )
            for row in rows
        ]

    def record(self, migration: Migration, applied_at: datetime, execution_ms: int) -> None:
        self._conn.execute(
            f'INSERT INTO "{self._table}" (version, name, checksum, applied_at, execution_ms) '
            "VALUES (?, ?, ?, ?, ?)",
            (
                migration.version,
                migration.name,
                migration.checksum,
                applied_at.isoformat(timespec="seconds"),
                execution_ms,
            ),
        )

    def remove(self, version: int) -> None:
        self._conn.execute(f'DELETE FROM "{self._table}" WHERE version = ?', (version,))

    def update_checksum(self, version: int, new_checksum: str) -> None:
        self._conn.execute(
            f'UPDATE "{self._table}" SET checksum = ? WHERE version = ?', (new_checksum, version)
        )
