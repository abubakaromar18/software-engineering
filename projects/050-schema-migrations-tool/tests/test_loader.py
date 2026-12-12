import pytest

from schema_migrate.errors import MigrationLoadError
from schema_migrate.loader import load_migrations, scaffold
from schema_migrate.sqlscript import checksum

from conftest import EXAMPLES


def test_loads_examples_in_version_order():
    migrations = load_migrations(EXAMPLES)
    assert [m.version for m in migrations] == [1, 2, 3, 4]
    assert migrations[0].label == "0001_create_users"
    assert migrations[3].reversible is False
    assert all(m.checksum == checksum(m.up_sql) for m in migrations)


def test_non_sql_files_are_ignored(write_migrations):
    directory = write_migrations({"README.md": "# notes", "1_a.up.sql": "SELECT 1;"})
    assert [m.name for m in load_migrations(directory)] == ["a"]


@pytest.mark.parametrize(
    "files, message",
    [
        ({"1-a.up.sql": "SELECT 1;"}, "expected NNNN_name"),
        ({"0_a.up.sql": "SELECT 1;"}, "1 or greater"),
        ({"1_a.up.sql": "SELECT 1;", "1_b.up.sql": "SELECT 1;"}, "already used by 'a'"),
        ({"1_a.up.sql": "SELECT 1;", "0001_a.up.sql": "SELECT 1;"}, "duplicate up"),
        ({"1_a.down.sql": "SELECT 1;"}, "no up script"),
        ({"1_a.up.sql": "  \n"}, "empty"),
    ],
)
def test_malformed_directories_are_rejected(write_migrations, files, message):
    with pytest.raises(MigrationLoadError, match=message):
        load_migrations(write_migrations(files))


def test_all_naming_problems_are_reported_together(write_migrations):
    directory = write_migrations({"x.sql": "", "1-a.up.sql": "", "2_b.down.sql": ""})
    with pytest.raises(MigrationLoadError) as info:
        load_migrations(directory)
    assert str(info.value).count("\n  - ") == 3


def test_missing_directory(tmp_path):
    with pytest.raises(MigrationLoadError, match="not found"):
        load_migrations(tmp_path / "nope")


def test_scaffold_numbers_after_highest_version(write_migrations):
    directory = write_migrations({"0007_x.up.sql": "SELECT 1;"})
    up, down = scaffold(directory, "Add Users Email-Index", load_migrations(directory))
    assert up.name == "0008_add_users_email_index.up.sql"
    assert down.name == "0008_add_users_email_index.down.sql"
    assert [m.version for m in load_migrations(directory)] == [7, 8]


def test_scaffold_rejects_names_without_letters_or_digits(tmp_path):
    with pytest.raises(MigrationLoadError):
        scaffold(tmp_path, "!!!", [])
