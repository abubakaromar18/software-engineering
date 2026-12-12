"""Immutable value objects shared by every layer."""

from __future__ import annotations

import enum
from dataclasses import dataclass
from datetime import datetime


@dataclass(frozen=True, slots=True)
class Migration:
    """A migration as loaded from disk.

    ``down_sql`` is ``None`` for an irreversible migration (no ``.down.sql``
    file). ``checksum`` covers the *up* script only: that is the part whose
    effect is already baked into databases, so it is the part that must not
    change after release.
    """

    version: int
    name: str
    up_sql: str
    down_sql: str | None
    checksum: str

    @property
    def label(self) -> str:
        return f"{self.version:04d}_{self.name}"

    @property
    def reversible(self) -> bool:
        return self.down_sql is not None


@dataclass(frozen=True, slots=True)
class AppliedMigration:
    """One row of the history table."""

    version: int
    name: str
    checksum: str
    applied_at: datetime
    execution_ms: int


class Direction(enum.Enum):
    UP = "up"
    DOWN = "down"


@dataclass(frozen=True, slots=True)
class Step:
    """One planned unit of work: run ``migration`` in ``direction``."""

    migration: Migration
    direction: Direction

    @property
    def sql(self) -> str:
        if self.direction is Direction.UP:
            return self.migration.up_sql
        # The planner refuses irreversible steps, so this is always set here.
        assert self.migration.down_sql is not None
        return self.migration.down_sql


class State(enum.Enum):
    APPLIED = "applied"
    PENDING = "pending"
    MODIFIED = "modified"  # applied, but the file's checksum has changed since
    MISSING = "missing"  # applied, but the file no longer exists
    OUT_OF_ORDER = "out-of-order"  # pending, yet older than the newest applied version


@dataclass(frozen=True, slots=True)
class StatusRow:
    version: int
    name: str
    state: State
    applied_at: datetime | None
