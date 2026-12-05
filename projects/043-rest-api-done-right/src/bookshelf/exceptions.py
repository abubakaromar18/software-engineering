"""Application-level exceptions.

Lower layers raise these; ``problems.py`` is the only place that knows how
each one maps to an HTTP status and a problem type. Keeping the mapping in
one table means adding an error never means touching route handlers.
"""

from __future__ import annotations


class BookshelfError(Exception):
    """Base class for every error this application raises deliberately."""

    def __init__(self, detail: str) -> None:
        super().__init__(detail)
        self.detail = detail


class BookNotFound(BookshelfError):
    def __init__(self, book_id: str) -> None:
        super().__init__(f"No book with id '{book_id}'.")
        self.book_id = book_id


class DuplicateIsbn(BookshelfError):
    def __init__(self, isbn: str, existing_id: str) -> None:
        super().__init__(f"ISBN {isbn} is already used by book '{existing_id}'.")
        self.isbn = isbn
        self.existing_id = existing_id


class VersionConflict(BookshelfError):
    """A compare-and-swap write lost a race with a concurrent writer."""


class PreconditionFailed(BookshelfError):
    """The client's If-Match validator does not match the current representation."""


class PreconditionRequired(BookshelfError):
    """A state-changing request arrived without a required If-Match header."""


class InvalidQuery(BookshelfError):
    """Query parameters are individually valid but unusable (bad sort, stale cursor...)."""
