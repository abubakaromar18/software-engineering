"""Exception hierarchy.

Every error the tool raises on purpose derives from ``MigrationError`` so the
CLI can catch one type, print a clean message and exit with status 2, while
genuine bugs still surface as tracebacks.
"""

from __future__ import annotations


class MigrationError(Exception):
    """Base class for all expected, user-facing failures."""


class ConfigError(MigrationError):
    """Invalid configuration (bad table name, missing directory, ...)."""


class MigrationLoadError(MigrationError):
    """The migrations directory is malformed: bad file names, duplicates, gaps."""


class ValidationError(MigrationError):
    """Applied history and files on disk disagree.

    Carries every problem found, not just the first, so one run tells the
    user everything they need to fix.
    """

    def __init__(self, problems: list[str]) -> None:
        self.problems = list(problems)
        super().__init__("migration history is inconsistent:\n  - " + "\n  - ".join(problems))


class IrreversibleMigrationError(MigrationError):
    """A rollback was requested through a migration that has no down script."""


class MigrationFailedError(MigrationError):
    """A migration's SQL raised; its transaction was rolled back."""

    def __init__(self, version: int, name: str, statement: str, cause: Exception) -> None:
        self.version = version
        self.name = name
        self.statement = statement
        self.cause = cause
        preview = " ".join(statement.split())
        if len(preview) > 120:
            preview = preview[:117] + "..."
        super().__init__(
            f"migration {version:04d} ({name}) failed and was rolled back: {cause}\n"
            f"  while executing: {preview}"
        )
