import sqlite3

import pytest

from schema_migrate.errors import (
    IrreversibleMigrationError,
    MigrationError,
    MigrationFailedError,
    ValidationError,
)
from schema_migrate.models import Direction, State

from conftest import FIXED_TIME, columns, tables


def labels(plan):
    return [(s.migration.version, s.direction) for s in plan]


# ------------------------------------------------------------------- up


def test_fresh_database_has_no_history(make_migrator, conn):
    migrator = make_migrator()
    assert migrator.current_version() == 0
    assert [r.state for r in migrator.status()] == [State.PENDING] * 4
    assert "schema_migrations" not in tables(conn)  # status is read-only


def test_up_applies_everything_and_records_history(make_migrator, conn):
    migrator = make_migrator()
    result = migrator.apply(migrator.plan_up())

    assert [s.migration.version for s in result.steps] == [1, 2, 3, 4]
    assert {"users", "posts", "schema_migrations"} <= tables(conn)
    assert "display_name" in columns(conn, "users")
    assert conn.execute("SELECT display_name FROM users").fetchone() == ("admin",)
    applied = migrator.applied()
    assert [a.version for a in applied] == [1, 2, 3, 4]
    assert all(a.applied_at == FIXED_TIME for a in applied)
    assert migrator.current_version() == 4


def test_up_is_idempotent(make_migrator):
    migrator = make_migrator()
    migrator.apply(migrator.plan_up())
    assert migrator.plan_up() == []


def test_up_to_target_stops_there(make_migrator, conn):
    migrator = make_migrator()
    migrator.apply(migrator.plan_up(target=2))
    assert migrator.current_version() == 2
    assert "display_name" not in columns(conn, "users")
    assert labels(migrator.plan_up()) == [(3, Direction.UP), (4, Direction.UP)]


def test_up_target_must_exist_and_not_be_behind(make_migrator):
    migrator = make_migrator()
    with pytest.raises(MigrationError, match="no migration with version 9"):
        migrator.plan_up(target=9)
    migrator.apply(migrator.plan_up(target=3))
    with pytest.raises(MigrationError, match="use 'down'"):
        migrator.plan_up(target=2)


def test_trigger_from_example_works(make_migrator, conn):
    migrator = make_migrator()
    migrator.apply(migrator.plan_up(target=2))
    conn.execute("INSERT INTO users (email) VALUES ('a@b.test')")
    conn.execute("INSERT INTO posts (user_id, title, updated_at) VALUES (1, 't', '2000-01-01')")
    conn.execute("UPDATE posts SET title = 'new'")
    (updated,) = conn.execute("SELECT updated_at FROM posts").fetchone()
    assert updated != "2000-01-01"


# -------------------------------------------------------------- failures


BROKEN = {
    "1_one.up.sql": "CREATE TABLE one (x);",
    "1_one.down.sql": "DROP TABLE one;",
    "2_two.up.sql": "CREATE TABLE two (x);\nINSERT INTO nowhere VALUES (1);",
    "2_two.down.sql": "DROP TABLE two;",
}


def test_failed_migration_rolls_back_its_own_statements(write_migrations, make_migrator, conn):
    migrator = make_migrator(write_migrations(BROKEN))
    with pytest.raises(MigrationFailedError) as info:
        migrator.apply(migrator.plan_up())

    assert info.value.version == 2
    assert "INSERT INTO nowhere" in info.value.statement
    assert "no such table: nowhere" in str(info.value)
    # Step 1 committed; step 2's CREATE TABLE was rolled back with its INSERT.
    assert "one" in tables(conn) and "two" not in tables(conn)
    assert migrator.current_version() == 1
    assert not conn.in_transaction


def test_atomic_mode_rolls_back_the_whole_plan(write_migrations, make_migrator, conn):
    migrator = make_migrator(write_migrations(BROKEN))
    with pytest.raises(MigrationFailedError):
        migrator.apply(migrator.plan_up(), atomic=True)
    assert "one" not in tables(conn)
    assert migrator.current_version() == 0


def test_unterminated_sql_fails_cleanly(write_migrations, make_migrator, conn):
    migrator = make_migrator(write_migrations({"1_a.up.sql": "CREATE TABLE a (x)"}))
    with pytest.raises(MigrationFailedError, match="unterminated"):
        migrator.apply(migrator.plan_up())
    assert migrator.current_version() == 0


def test_requires_autocommit_connection():
    from schema_migrate.migrator import Migrator

    with pytest.raises(MigrationError, match="isolation_level"):
        Migrator(sqlite3.connect(":memory:"), [])


# -------------------------------------------------------------------- down


def test_down_steps_rolls_back_newest_first(make_migrator, conn):
    migrator = make_migrator()
    migrator.apply(migrator.plan_up(target=3))
    plan = migrator.plan_down(steps=2)
    assert labels(plan) == [(3, Direction.DOWN), (2, Direction.DOWN)]
    migrator.apply(plan)
    assert migrator.current_version() == 1
    assert "posts" not in tables(conn)
    assert columns(conn, "users") == ["id", "email", "created_at"]


def test_down_to_zero_rolls_back_everything(make_migrator, conn):
    migrator = make_migrator()
    migrator.apply(migrator.plan_up(target=3))
    migrator.apply(migrator.plan_down(target=0))
    assert migrator.current_version() == 0
    assert tables(conn) == {"schema_migrations"}


def test_round_trip_restores_identical_schema(make_migrator, conn):
    def schema():
        return sorted(
            conn.execute(
                "SELECT type, name, sql FROM sqlite_master WHERE name != 'schema_migrations'"
            ).fetchall()
        )

    migrator = make_migrator()
    migrator.apply(migrator.plan_up(target=1))
    before = schema()
    migrator.apply(migrator.plan_up(target=3))
    migrator.apply(migrator.plan_down(target=1))
    assert schema() == before


def test_irreversible_migration_blocks_rollback_before_anything_runs(make_migrator):
    migrator = make_migrator()
    migrator.apply(migrator.plan_up())
    with pytest.raises(IrreversibleMigrationError, match="0004_seed_admin"):
        migrator.plan_down(target=2)
    assert migrator.current_version() == 4


@pytest.mark.parametrize(
    "kwargs, message",
    [
        ({}, "exactly one"),
        ({"steps": 1, "target": 1}, "exactly one"),
        ({"steps": 0}, "at least 1"),
        ({"target": -1}, "0 or greater"),
        ({"target": 7}, "not an applied version"),
    ],
)
def test_down_argument_validation(make_migrator, kwargs, message):
    migrator = make_migrator()
    migrator.apply(migrator.plan_up(target=2))
    with pytest.raises(MigrationError, match=message):
        migrator.plan_down(**kwargs)


def test_down_with_nothing_applied_is_empty(make_migrator):
    assert make_migrator().plan_down(steps=3) == []


# --------------------------------------------------------- drift & ordering


def test_edited_applied_migration_is_detected_and_blocks(write_migrations, make_migrator):
    directory = write_migrations({"1_a.up.sql": "CREATE TABLE a (x);"})
    make_migrator(directory).apply(make_migrator(directory).plan_up())

    (directory / "1_a.up.sql").write_text("CREATE TABLE a (x, y);")
    migrator = make_migrator(directory)
    assert migrator.status()[0].state is State.MODIFIED
    with pytest.raises(ValidationError, match="checksum mismatch"):
        migrator.plan_up()


def test_whitespace_only_edit_is_not_drift(write_migrations, make_migrator):
    directory = write_migrations({"1_a.up.sql": "CREATE TABLE a (x);\n"})
    make_migrator(directory).apply(make_migrator(directory).plan_up())
    (directory / "1_a.up.sql").write_text("CREATE TABLE a (x);   \r\n\r\n")
    make_migrator(directory).validate()


def test_repair_accepts_new_checksum_without_rerunning(write_migrations, make_migrator, conn):
    directory = write_migrations({"1_a.up.sql": "CREATE TABLE a (x);"})
    make_migrator(directory).apply(make_migrator(directory).plan_up())
    (directory / "1_a.up.sql").write_text("-- documented\nCREATE TABLE a (x);")

    migrator = make_migrator(directory)
    assert migrator.repair() == [1]
    migrator.validate()
    assert migrator.repair() == []
    assert columns(conn, "a") == ["x"]


def test_deleted_applied_migration_is_reported_missing(write_migrations, make_migrator):
    directory = write_migrations(
        {"1_a.up.sql": "CREATE TABLE a (x);", "2_b.up.sql": "CREATE TABLE b (x);"}
    )
    make_migrator(directory).apply(make_migrator(directory).plan_up())
    (directory / "2_b.up.sql").unlink()

    migrator = make_migrator(directory)
    assert [r.state for r in migrator.status()] == [State.APPLIED, State.MISSING]
    with pytest.raises(ValidationError) as info:
        migrator.plan_down(steps=1)
    assert "file is missing" in info.value.problems[0]


def test_out_of_order_migration_is_refused_unless_allowed(write_migrations, make_migrator, conn):
    directory = write_migrations(
        {"1_a.up.sql": "CREATE TABLE a (x);", "3_c.up.sql": "CREATE TABLE c (x);"}
    )
    make_migrator(directory).apply(make_migrator(directory).plan_up())
    # A teammate's branch lands with a lower version number.
    write_migrations({"2_b.up.sql": "CREATE TABLE b (x);"})

    migrator = make_migrator(directory)
    assert migrator.status()[1].state is State.OUT_OF_ORDER
    with pytest.raises(MigrationError, match="older than the current version 3"):
        migrator.plan_up()

    lenient = make_migrator(directory, allow_out_of_order=True)
    lenient.apply(lenient.plan_up())
    assert "b" in tables(conn)
    assert lenient.current_version() == 3


def test_custom_history_table(make_migrator, conn):
    migrator = make_migrator(table="_migrations")
    migrator.apply(migrator.plan_up(target=1))
    assert "_migrations" in tables(conn) and "schema_migrations" not in tables(conn)


def test_concurrent_migrator_waits_for_write_lock(tmp_path, write_migrations):
    """BEGIN IMMEDIATE means a second writer is blocked, not interleaved."""
    from schema_migrate.loader import load_migrations
    from schema_migrate.migrator import Migrator

    db = tmp_path / "app.db"
    holder = sqlite3.connect(db, isolation_level=None)
    holder.execute("BEGIN IMMEDIATE")
    try:
        other = sqlite3.connect(db, isolation_level=None, timeout=0.05)
        migrator = Migrator(other, load_migrations(write_migrations({"1_a.up.sql": "SELECT 1;"})))
        with pytest.raises(sqlite3.OperationalError, match="locked"):
            migrator.apply(migrator.plan_up())
        other.close()
    finally:
        holder.execute("ROLLBACK")
        holder.close()
