"""Application service: use cases for the books resource.

Route handlers stay thin (parse HTTP -> call service -> render HTTP); this
layer owns the rules: precondition checks, merge-patch semantics, page-size
limits. It knows about ETags because optimistic concurrency is part of the
use case, but it never builds HTTP responses itself.
"""

from __future__ import annotations

from dataclasses import dataclass
from typing import Any

from . import etag as etags
from .config import Settings
from .exceptions import InvalidQuery, PreconditionFailed, PreconditionRequired
from .merge_patch import apply_merge_patch
from .models import Book, BookFields, BookPage
from .query import BookFilter, paginate, parse_sort
from .repository import BookRecord, BookRepository


@dataclass(frozen=True)
class Versioned:
    """A representation together with its entity tag."""

    book: Book
    etag: str


@dataclass(frozen=True)
class Listing:
    page: BookPage
    etag: str


class BookService:
    def __init__(self, repository: BookRepository, settings: Settings) -> None:
        self._repo = repository
        self._settings = settings

    # -- queries -------------------------------------------------------------

    def get(self, book_id: str) -> Versioned:
        return self._versioned(self._repo.get(book_id))

    def list(
        self, flt: BookFilter, sort: str | None, limit: int | None, cursor: str | None
    ) -> Listing:
        page_size = self._settings.default_page_size if limit is None else limit
        if not 1 <= page_size <= self._settings.max_page_size:
            raise InvalidQuery(f"limit must be between 1 and {self._settings.max_page_size}.")
        page = paginate(
            self._repo.all(), flt, parse_sort(sort), limit=page_size, cursor=cursor
        )
        body = BookPage(
            items=[r.to_schema() for r in page.items],
            limit=page_size,
            next_cursor=page.next_cursor,
        )
        # Collections get a *weak* tag: semantically equivalent, not byte-identical.
        return Listing(body, etags.compute_etag(body.model_dump(mode="json"), weak=True))

    # -- commands ------------------------------------------------------------

    def create(self, fields: BookFields) -> Versioned:
        return self._versioned(self._repo.add(fields))

    def replace(self, book_id: str, fields: BookFields, if_match: str | None) -> Versioned:
        current = self._checked(book_id, if_match)
        return self._versioned(
            self._repo.replace(book_id, fields, expected_version=current.version)
        )

    def patch(self, book_id: str, patch: dict[str, Any], if_match: str | None) -> Versioned:
        current = self._checked(book_id, if_match)
        merged = apply_merge_patch(current.fields.model_dump(mode="json"), patch)
        # Re-validate the *whole* resulting document, so a patch can never
        # leave a book in a state a PUT would have rejected. Errors surface
        # as a pydantic ValidationError, rendered as 422 problem+json.
        fields = BookFields.model_validate(merged)
        return self._versioned(
            self._repo.replace(book_id, fields, expected_version=current.version)
        )

    def delete(self, book_id: str, if_match: str | None) -> None:
        current = self._checked(book_id, if_match)
        self._repo.delete(book_id, expected_version=current.version)

    # -- helpers -------------------------------------------------------------

    @staticmethod
    def _versioned(record: BookRecord) -> Versioned:
        book = record.to_schema()
        return Versioned(book, etags.compute_etag(book.model_dump(mode="json")))

    def _checked(self, book_id: str, if_match: str | None) -> BookRecord:
        """Load a record and enforce the If-Match precondition against it.

        The returned record's version is then used for a compare-and-swap
        write, closing the window between this check and the update.
        """
        record = self._repo.get(book_id)
        if if_match is None:
            if self._settings.require_if_match:
                raise PreconditionRequired(
                    "This request must be conditional: send If-Match with the book's ETag."
                )
            return record
        if not etags.if_match_satisfied(if_match, self._versioned(record).etag):
            raise PreconditionFailed(
                "The book has changed since you fetched it; GET it again and reapply your change."
            )
        return record

