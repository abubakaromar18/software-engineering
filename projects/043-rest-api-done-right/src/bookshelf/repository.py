"""Persistence port and an in-memory adapter.

The service depends on the ``BookRepository`` protocol, not on this concrete
class, so a SQL-backed adapter could be swapped in without touching HTTP or
business logic. Writes are compare-and-swap on a per-record version number,
which is what makes If-Match safe against races between "check" and "write".
"""

from __future__ import annotations

import threading
import uuid
from dataclasses import dataclass, replace
from datetime import datetime, timezone
from typing import Callable, Protocol

from .exceptions import BookNotFound, DuplicateIsbn, VersionConflict
from .models import Book, BookFields

Clock = Callable[[], datetime]
IdFactory = Callable[[], str]


def utc_now() -> datetime:
    return datetime.now(timezone.utc)


def new_id() -> str:
    return uuid.uuid4().hex


@dataclass(frozen=True)
class BookRecord:
    """A stored book: client fields plus server-managed metadata."""

    id: str
    fields: BookFields
    created_at: datetime
    updated_at: datetime
    version: int = 1

    def to_schema(self) -> Book:
        return Book(
            id=self.id,
            created_at=self.created_at,
            updated_at=self.updated_at,
            **self.fields.model_dump(),
        )


class BookRepository(Protocol):
    def add(self, fields: BookFields) -> BookRecord: ...

    def get(self, book_id: str) -> BookRecord: ...

    def all(self) -> list[BookRecord]: ...

    def replace(self, book_id: str, fields: BookFields, *, expected_version: int) -> BookRecord: ...

    def delete(self, book_id: str, *, expected_version: int) -> None: ...


class InMemoryBookRepository:
    """Thread-safe dictionary-backed repository.

    The clock and id factory are injectable so tests can make timestamps and
    ordering deterministic.
    """

    def __init__(self, clock: Clock = utc_now, id_factory: IdFactory = new_id) -> None:
        self._clock = clock
        self._new_id = id_factory
        self._books: dict[str, BookRecord] = {}
        self._lock = threading.Lock()

    def add(self, fields: BookFields) -> BookRecord:
        with self._lock:
            self._ensure_isbn_free(fields.isbn, owner_id=None)
            now = self._clock()
            record = BookRecord(id=self._new_id(), fields=fields, created_at=now, updated_at=now)
            self._books[record.id] = record
            return record

    def get(self, book_id: str) -> BookRecord:
        with self._lock:
            return self._get_locked(book_id)

    def all(self) -> list[BookRecord]:
        with self._lock:
            return list(self._books.values())

    def replace(self, book_id: str, fields: BookFields, *, expected_version: int) -> BookRecord:
        with self._lock:
            current = self._get_locked(book_id)
            self._check_version(current, expected_version)
            self._ensure_isbn_free(fields.isbn, owner_id=book_id)
            updated = replace(
                current, fields=fields, updated_at=self._clock(), version=current.version + 1
            )
            self._books[book_id] = updated
            return updated

    def delete(self, book_id: str, *, expected_version: int) -> None:
        with self._lock:
            current = self._get_locked(book_id)
            self._check_version(current, expected_version)
            del self._books[book_id]

    # -- helpers (caller must hold the lock) ---------------------------------

    def _get_locked(self, book_id: str) -> BookRecord:
        try:
            return self._books[book_id]
        except KeyError:
            raise BookNotFound(book_id) from None

    @staticmethod
    def _check_version(current: BookRecord, expected_version: int) -> None:
        if current.version != expected_version:
            raise VersionConflict(
                f"Book '{current.id}' was modified concurrently; fetch it again and retry."
            )

    def _ensure_isbn_free(self, isbn: str | None, *, owner_id: str | None) -> None:
        if isbn is None:
            return
        for record in self._books.values():
            if record.fields.isbn == isbn and record.id != owner_id:
                raise DuplicateIsbn(isbn, record.id)
