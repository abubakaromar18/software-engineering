"""Pydantic schemas: the API's public contract.

These models drive request validation, response serialisation and the
generated OpenAPI document, so they are the single source of truth for what
a book looks like on the wire.
"""

from __future__ import annotations

from datetime import datetime
from enum import Enum

from pydantic import BaseModel, ConfigDict, Field, field_validator

ISBN_PATTERN = r"^(?:\d{9}[\dX]|\d{13})$"
MAX_TAGS = 10
MAX_TAG_LENGTH = 30


class Genre(str, Enum):
    FICTION = "fiction"
    NON_FICTION = "non-fiction"
    FANTASY = "fantasy"
    MYSTERY = "mystery"
    SCIENCE = "science"
    HISTORY = "history"
    BIOGRAPHY = "biography"
    TECHNOLOGY = "technology"


class BookFields(BaseModel):
    """The client-writable fields of a book (used for POST, PUT and PATCH)."""

    model_config = ConfigDict(
        extra="forbid",
        str_strip_whitespace=True,
        json_schema_extra={
            "examples": [
                {
                    "title": "The Pragmatic Programmer",
                    "author": "Andrew Hunt",
                    "year": 1999,
                    "genre": "technology",
                    "isbn": "9780201616224",
                    "tags": ["craft", "classic"],
                }
            ]
        },
    )

    title: str = Field(min_length=1, max_length=200)
    author: str = Field(min_length=1, max_length=120)
    year: int = Field(ge=1450, le=2100, description="Year of first publication.")
    genre: Genre
    isbn: str | None = Field(
        default=None,
        pattern=ISBN_PATTERN,
        description="ISBN-10 or ISBN-13 without hyphens. Unique across the shelf.",
    )
    tags: list[str] = Field(default_factory=list, max_length=MAX_TAGS)

    @field_validator("tags")
    @classmethod
    def _normalise_tags(cls, tags: list[str]) -> list[str]:
        """Lower-case, trim and de-duplicate tags while keeping their order."""
        seen: dict[str, None] = {}
        for raw in tags:
            tag = raw.strip().lower()
            if not tag:
                raise ValueError("tags must not be blank")
            if len(tag) > MAX_TAG_LENGTH:
                raise ValueError(f"tags must be at most {MAX_TAG_LENGTH} characters")
            seen.setdefault(tag, None)
        return list(seen)


class Book(BookFields):
    """A book as returned by the API, including server-managed fields."""

    id: str = Field(description="Server-assigned identifier.")
    created_at: datetime
    updated_at: datetime


class BookPage(BaseModel):
    """One page of a collection listing."""

    items: list[Book]
    limit: int = Field(description="The page size that was applied.")
    next_cursor: str | None = Field(
        description="Opaque cursor for the next page, or null on the last page. "
        "Also advertised in the Link header with rel=\"next\"."
    )


class FieldError(BaseModel):
    location: str = Field(examples=["body.year"])
    message: str = Field(examples=["Input should be greater than or equal to 1450"])


class Problem(BaseModel):
    """RFC 9457 Problem Details object (media type application/problem+json)."""

    model_config = ConfigDict(extra="allow")

    type: str = Field(examples=["https://bookshelf.example/problems/not-found"])
    title: str = Field(examples=["Resource not found"])
    status: int = Field(examples=[404])
    detail: str | None = Field(default=None, examples=["No book with id '42'."])
    instance: str | None = Field(default=None, examples=["/v1/books/42"])
    errors: list[FieldError] | None = Field(
        default=None, description="Present on validation problems: one entry per invalid field."
    )
