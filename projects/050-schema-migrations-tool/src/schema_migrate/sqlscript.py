"""Turning a migration file into individual statements, and fingerprinting it.

Why split at all? ``sqlite3.Connection.executescript`` would run a whole
script in one call, but it issues its own ``COMMIT`` first and runs each
statement in autocommit mode, which defeats the per-migration transaction
the migrator relies on. Executing statements one by one inside an explicit
``BEGIN``/``COMMIT`` keeps the migration atomic and also lets an error report
name the exact statement that failed.

Splitting on ``;`` naively breaks on semicolons inside string literals,
comments and ``CREATE TRIGGER ... BEGIN ...; END;`` bodies. Instead of
writing a tokenizer, we lean on SQLite's own ``sqlite3.complete_statement``,
which already understands all three: we cut at a semicolon only when the text
so far is a complete statement according to SQLite itself.
"""

from __future__ import annotations

import hashlib
import sqlite3


def split_statements(script: str) -> list[str]:
    """Split ``script`` into complete SQL statements, dropping empty ones.

    Raises ``ValueError`` if the script ends with an unterminated statement,
    since running a truncated migration silently would be far worse.
    """
    statements: list[str] = []
    buffer: list[str] = []
    for char in script:
        buffer.append(char)
        if char == ";":
            candidate = "".join(buffer)
            if sqlite3.complete_statement(candidate):
                if _has_code(candidate):
                    statements.append(candidate.strip())
                buffer.clear()
    tail = "".join(buffer)
    if _has_code(tail):
        raise ValueError(f"unterminated SQL statement (missing ';'?): {tail.strip()[:80]}")
    return statements


def _has_code(text: str) -> bool:
    """True if ``text`` contains something other than whitespace, comments and ';'."""
    return bool(_strip_comments(text).replace(";", "").strip())


def _strip_comments(text: str) -> str:
    """Remove ``--`` and ``/* */`` comments, leaving string literals intact."""
    out: list[str] = []
    i, n = 0, len(text)
    while i < n:
        ch = text[i]
        if ch in ("'", '"'):
            end = text.find(ch, i + 1)
            end = n if end == -1 else end + 1
            out.append(text[i:end])
            i = end
        elif text.startswith("--", i):
            newline = text.find("\n", i)
            i = n if newline == -1 else newline
        elif text.startswith("/*", i):
            close = text.find("*/", i + 2)
            i = n if close == -1 else close + 2
        else:
            out.append(ch)
            i += 1
    return "".join(out)


def normalize(script: str) -> str:
    """Canonical form used for checksums.

    Line-ending and trailing-whitespace differences come from editors and git
    settings, not from authors changing a migration, so they must not count as
    drift. Everything else (including comments) does.
    """
    lines = script.replace("\r\n", "\n").replace("\r", "\n").split("\n")
    return "\n".join(line.rstrip() for line in lines).strip("\n")


def checksum(script: str) -> str:
    """SHA-256 of the normalized script, as hex."""
    return hashlib.sha256(normalize(script).encode("utf-8")).hexdigest()
