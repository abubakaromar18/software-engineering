import pytest

from schema_migrate.config import ENV_DATABASE, ENV_DIR, ENV_TABLE, Config, connect
from schema_migrate.errors import ConfigError
from schema_migrate.history import HistoryStore


def test_flags_override_environment():
    env = {ENV_DATABASE: "env.db", ENV_DIR: "env_dir", ENV_TABLE: "env_table"}
    config = Config.resolve(database="flag.db", migrations_dir="flag_dir", table="t", env=env)
    assert (config.database, str(config.migrations_dir), config.table) == (
        "flag.db",
        "flag_dir",
        "t",
    )


def test_environment_used_when_flags_absent():
    env = {ENV_DATABASE: "env.db", ENV_DIR: "env_dir", ENV_TABLE: "env_table"}
    config = Config.resolve(database=None, migrations_dir=None, table=None, env=env)
    assert (config.database, str(config.migrations_dir), config.table) == (
        "env.db",
        "env_dir",
        "env_table",
    )


def test_defaults():
    config = Config.resolve(database="x.db", migrations_dir=None, table=None, env={})
    assert str(config.migrations_dir) == "migrations"
    assert config.table == "schema_migrations"


def test_database_is_required():
    with pytest.raises(ConfigError, match="no database"):
        Config.resolve(database=None, migrations_dir=None, table=None, env={})


@pytest.mark.parametrize("name", ['x"; DROP TABLE users; --', "1abc", "has space", ""])
def test_table_name_is_validated_against_injection(name, conn):
    with pytest.raises(ConfigError):
        Config.resolve(database="x.db", migrations_dir=None, table=name or "-", env={})
    with pytest.raises(ConfigError):
        HistoryStore(conn, name)


def test_connect_enables_foreign_keys_and_autocommit(tmp_path):
    conn = connect(str(tmp_path / "a.db"))
    try:
        assert conn.isolation_level is None
        assert conn.execute("PRAGMA foreign_keys").fetchone() == (1,)
    finally:
        conn.close()


def test_connect_reports_unopenable_path(tmp_path):
    with pytest.raises(ConfigError, match="cannot open"):
        connect(str(tmp_path / "missing-dir" / "a.db"))


def test_history_is_empty_before_table_exists(conn):
    store = HistoryStore(conn)
    assert not store.exists()
    assert store.applied() == []
    store.ensure_table()
    store.ensure_table()  # idempotent
    assert store.exists()
