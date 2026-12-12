import io
import shutil

import pytest

from schema_migrate.cli import EXIT_ERROR, EXIT_INVALID, EXIT_OK, main

from conftest import EXAMPLES


@pytest.fixture
def workspace(tmp_path, monkeypatch):
    shutil.copytree(EXAMPLES, tmp_path / "migrations")
    monkeypatch.chdir(tmp_path)
    monkeypatch.delenv("SCHEMA_MIGRATE_DATABASE", raising=False)
    monkeypatch.delenv("SCHEMA_MIGRATE_DIR", raising=False)
    return tmp_path


def run(*argv):
    out = io.StringIO()
    code = main(["--database", "app.db", *argv], out=out)
    return code, out.getvalue()


def test_status_up_status(workspace):
    code, out = run("status")
    assert code == EXIT_OK
    assert "0001_create_users      pending" in out
    assert "current version: 0" in out

    code, out = run("up")
    assert code == EXIT_OK
    assert "↑ 0004_seed_admin" in out
    assert out.strip().endswith("current version: 4")

    code, out = run("status")
    assert "applied" in out and "pending" not in out

    code, out = run("up")
    assert "nothing to do (current version: 4)" in out


def test_dry_run_changes_nothing(workspace):
    code, out = run("up", "--to", "2", "--dry-run")
    assert code == EXIT_OK
    assert "↑ 0001_create_users\n  ↑ 0002_create_posts" in out
    assert "current version: 0" in run("status")[1]


def test_down_and_irreversible_error(workspace, capsys):
    run("up", "--to", "3")
    code, out = run("down", "--steps", "1")
    assert code == EXIT_OK and "↓ 0003_add_display_name" in out

    run("up")
    code, _ = run("down", "--to", "0")
    assert code == EXIT_ERROR
    assert "irreversible" in capsys.readouterr().err


def test_validate_and_repair(workspace, capsys):
    run("up")
    assert run("validate") == (EXIT_OK, "ok: 4 applied migration(s) match their files\n")

    path = workspace / "migrations" / "0001_create_users.up.sql"
    path.write_text(path.read_text() + "\n-- reviewed\n")
    code, _ = run("validate")
    assert code == EXIT_INVALID
    assert "0001_create_users was modified" in capsys.readouterr().err

    assert run("repair") == (EXIT_OK, "updated checksum for version 1\n")
    assert run("validate")[0] == EXIT_OK


def test_failed_migration_exit_code(workspace, capsys):
    (workspace / "migrations" / "0005_broken.up.sql").write_text("SELECT * FROM nowhere;")
    code, out = run("up")
    assert code == EXIT_ERROR
    assert "0005 (broken) failed and was rolled back" in capsys.readouterr().err


def test_new_scaffolds_next_version(workspace):
    out = io.StringIO()
    assert main(["new", "add tags"], out=out) == EXIT_OK
    assert "0005_add_tags.up.sql" in out.getvalue()
    assert (workspace / "migrations" / "0005_add_tags.down.sql").exists()


def test_missing_database_is_a_usage_error(workspace, capsys):
    assert main(["status"], out=io.StringIO()) == EXIT_ERROR
    assert "no database given" in capsys.readouterr().err
