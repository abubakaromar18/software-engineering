import pytest

from schema_migrate.sqlscript import checksum, normalize, split_statements


def test_splits_simple_statements_and_drops_blank_ones():
    script = "CREATE TABLE a (x);\n\n;\nCREATE TABLE b (y);\n"
    assert split_statements(script) == ["CREATE TABLE a (x);", "CREATE TABLE b (y);"]


def test_semicolon_inside_string_literal_does_not_split():
    script = "INSERT INTO t VALUES ('a;b');\nINSERT INTO t VALUES (\"c;d\");"
    assert len(split_statements(script)) == 2


def test_trigger_body_is_kept_whole():
    script = """
    CREATE TRIGGER trg AFTER INSERT ON t
    BEGIN
        UPDATE t SET x = 1;
        UPDATE t SET y = 2;
    END;
    SELECT 1;
    """
    statements = split_statements(script)
    assert len(statements) == 2
    assert statements[0].startswith("CREATE TRIGGER") and statements[0].endswith("END;")


def test_comment_only_chunks_are_dropped():
    script = "-- header; with a semicolon\n/* block; comment */\nSELECT 1; -- trailing\n"
    assert split_statements(script) == [
        "-- header; with a semicolon\n/* block; comment */\nSELECT 1;"
    ]


def test_comment_only_script_yields_nothing():
    assert split_statements("-- nothing to do here\n") == []


def test_unterminated_statement_is_an_error():
    with pytest.raises(ValueError, match="unterminated"):
        split_statements("CREATE TABLE a (x);\nCREATE TABLE b (y)")


def test_checksum_ignores_line_endings_and_trailing_whitespace():
    assert checksum("SELECT 1;  \r\nSELECT 2;\r\n\n") == checksum("SELECT 1;\nSELECT 2;")


def test_checksum_detects_real_changes_including_comments():
    assert checksum("SELECT 1;") != checksum("SELECT 2;")
    assert checksum("SELECT 1;") != checksum("-- note\nSELECT 1;")


def test_normalize_is_idempotent():
    text = "  a  \r\n b\t\n\n"
    assert normalize(normalize(text)) == normalize(text)
