"""Planning and executing migrations.

The migrator is split into two phases on purpose:

* **Planning** (``plan_up`` / ``plan_down``) is pure: it compares the files on
  disk with the history table and returns a list of ``Step`` objects, raising
  before anything runs if the request is unsafe (drifted checksums, a missing
  file, an irreversible step, an out-of-order migration).
* **Execution** (``apply``) runs a plan. Each step is one transaction holding
  the migration's statements *and* its history-table write, so a failure
  leaves the database exactly as it was before that step.

Because planning is side-effect free, ``--dry-run`` is just "plan and print".
"""

from __future__ import annotations

import sqlite3
import time
from collections.abc import Callable, Sequence
from dataclasses import dataclass, field
from datetime import UTC, datetime

from schema_migrate.errors import (
    IrreversibleMigrationError,
    MigrationError,
    MigrationFailedError,
    ValidationError,
)
from schema_migrate.history import HistoryStore
from schema_migrate.models import (
    AppliedMigration,
    Direction,
    Migration,
    State,
    StatusRow,
    Step,
)
from schema_migrate.sqlscript import split_statements

Clock = Callable[[], datetime]


def utc_now() -> datetime:
    return datetime.now(UTC)


@dataclass(frozen=True)
class RunResult:
    """What ``apply`` did, for reporting."""

    steps: list[Step] = field(default_factory=list)
    timings_ms: list[int] = field(default_factory=list)


class Migrator:
    def __init__(
        self,
        conn: sqlite3.Connection,
        migrations: Sequence[Migration],
        *,
        table: str = "schema_migrations",
        clock: Clock = utc_now,
        allow_out_of_order: bool = False,
    ) -> None:
        if conn.isolation_level is not None:
            # With Python's implicit transactions the driver would BEGIN/COMMIT
            # behind our back; we need to own transaction boundaries.
            raise MigrationError("connection must be opened with isolation_level=None")
        self._conn = conn
        self._migrations = sorted(migrations, key=lambda m: m.version)
        self._by_version = {m.version: m for m in self._migrations}
        self._history = HistoryStore(conn, table)
        self._clock = clock
        self._allow_out_of_order = allow_out_of_order

    # ------------------------------------------------------------------ queries

    def applied(self) -> list[AppliedMigration]:
        return self._history.applied()

    def current_version(self) -> int:
        applied = self.applied()
        return applied[-1].version if applied else 0

    def status(self) -> list[StatusRow]:
        """One row per version known either to the files or to the history table."""
        applied = {a.version: a for a in self.applied()}
        newest_applied = max(applied, default=0)
        rows: list[StatusRow] = []
        for version in sorted(set(applied) | set(self._by_version)):
            record = applied.get(version)
            migration = self._by_version.get(version)
            if record and migration is None:
                state = State.MISSING
            elif record and migration and record.checksum != migration.checksum:
                state = State.MODIFIED
            elif record:
                state = State.APPLIED
            elif version < newest_applied:
                state = State.OUT_OF_ORDER
            else:
                state = State.PENDING
            name = migration.name if migration else record.name  # type: ignore[union-attr]
            rows.append(StatusRow(version, name, state, record.applied_at if record else None))
        return rows

    def problems(self) -> list[str]:
        """Inconsistencies between history and files that block migrating."""
        issues = []
        for row in self.status():
            if row.state is State.MODIFIED:
                issues.append(
                    f"{row.version:04d}_{row.name} was modified after being applied "
                    "(checksum mismatch); restore the file or run 'repair' if the edit is harmless"
                )
            elif row.state is State.MISSING:
                issues.append(f"{row.version:04d}_{row.name} is applied but its file is missing")
        return issues

    def validate(self) -> None:
        issues = self.problems()
        if issues:
            raise ValidationError(issues)

    # ----------------------------------------------------------------- planning

    def plan_up(self, target: int | None = None) -> list[Step]:
        """Steps to bring the database up to ``target`` (default: latest)."""
        self.validate()
        applied = {a.version for a in self.applied()}
        current = max(applied, default=0)
        if target is not None:
            if target not in self._by_version:
                raise MigrationError(f"no migration with version {target}")
            if target < current:
                raise MigrationError(
                    f"target {target} is below the current version {current}; use 'down'"
                )

        pending = [
            m
            for m in self._migrations
            if m.version not in applied and (target is None or m.version <= target)
        ]
        late = [m for m in pending if m.version < current]
        if late and not self._allow_out_of_order:
            labels = ", ".join(m.label for m in late)
            raise MigrationError(
                f"pending migrations are older than the current version {current}: {labels}. "
                "This usually means two branches added migrations concurrently; renumber them "
                "or pass --allow-out-of-order"
            )
        return [Step(m, Direction.UP) for m in pending]

    def plan_down(self, *, steps: int | None = None, target: int | None = None) -> list[Step]:
        """Steps to roll back ``steps`` migrations, or down to ``target`` (exclusive).

        ``target=0`` rolls back everything. Exactly one of the two must be given.
        """
        if (steps is None) == (target is None):
            raise MigrationError("specify exactly one of steps or target")
        if steps is not None and steps < 1:
            raise MigrationError("steps must be at least 1")
        if target is not None and target < 0:
            raise MigrationError("target must be 0 or greater")

        self.validate()
        newest_first = sorted((a.version for a in self.applied()), reverse=True)
        if steps is not None:
            versions = newest_first[:steps]
        else:
            assert target is not None
            if target != 0 and target not in set(newest_first):
                raise MigrationError(f"target {target} is not an applied version")
            versions = [v for v in newest_first if v > target]

        plan = [Step(self._by_version[v], Direction.DOWN) for v in versions]
        # Refuse up front rather than half-way through a multi-step rollback.
        blocked = [s.migration.label for s in plan if not s.migration.reversible]
        if blocked:
            raise IrreversibleMigrationError(
                "cannot roll back irreversible migration(s) (no .down.sql): " + ", ".join(blocked)
            )
        return plan

    # ---------------------------------------------------------------- execution

    def apply(self, plan: Sequence[Step], *, atomic: bool = False) -> RunResult:
        """Execute ``plan``.

        By default each step commits independently, so a failure in step 3
        keeps steps 1-2. With ``atomic=True`` the whole plan is one
        transaction and a failure anywhere undoes all of it.
        """
        result = RunResult()
        if not plan:
            return result
        self._history.ensure_table()

        if atomic:
            self._begin()
            try:
                for step in plan:
                    result.timings_ms.append(self._run_step(step))
                    result.steps.append(step)
            except BaseException:
                self._conn.execute("ROLLBACK")
                result.steps.clear()
                result.timings_ms.clear()
                raise
            self._conn.execute("COMMIT")
            return result

        for step in plan:
            self._begin()
            try:
                elapsed = self._run_step(step)
            except BaseException:
                self._conn.execute("ROLLBACK")
                raise
            self._conn.execute("COMMIT")
            result.steps.append(step)
            result.timings_ms.append(elapsed)
        return result

    def repair(self) -> list[int]:
        """Accept the current file contents of modified migrations.

        This is an explicit, audited escape hatch for harmless edits (a fixed
        comment, say). It never re-runs SQL. Returns the versions updated.
        """
        modified = [r.version for r in self.status() if r.state is State.MODIFIED]
        if not modified:
            return []
        self._begin()
        try:
            for version in modified:
                self._history.update_checksum(version, self._by_version[version].checksum)
        except BaseException:
            self._conn.execute("ROLLBACK")
            raise
        self._conn.execute("COMMIT")
        return modified

    def _begin(self) -> None:
        # IMMEDIATE takes SQLite's write lock now, so two migrators started at
        # once serialize instead of both planning against the same state and
        # one failing half-way with SQLITE_BUSY.
        self._conn.execute("BEGIN IMMEDIATE")

    def _run_step(self, step: Step) -> int:
        migration = step.migration
        started = time.perf_counter()
        try:
            statements = split_statements(step.sql)
        except ValueError as exc:
            raise MigrationFailedError(migration.version, migration.name, step.sql, exc) from exc
        for statement in statements:
            try:
                self._conn.execute(statement)
            except sqlite3.Error as exc:
                raise MigrationFailedError(
                    migration.version, migration.name, statement, exc
                ) from exc
        elapsed_ms = round((time.perf_counter() - started) * 1000)
        if step.direction is Direction.UP:
            self._history.record(migration, self._clock(), elapsed_ms)
        else:
            self._history.remove(migration.version)
        return elapsed_ms
