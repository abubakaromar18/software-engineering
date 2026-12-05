"""Demo data, loaded only when BOOKSHELF_SEED_DEMO_DATA=true."""

from __future__ import annotations

from .models import BookFields
from .repository import BookRepository

DEMO_BOOKS: tuple[dict[str, object], ...] = (
    {"title": "The Pragmatic Programmer", "author": "Andrew Hunt", "year": 1999,
     "genre": "technology", "isbn": "9780201616224", "tags": ["craft", "classic"]},
    {"title": "Designing Data-Intensive Applications", "author": "Martin Kleppmann",
     "year": 2017, "genre": "technology", "isbn": "9781449373320", "tags": ["distributed"]},
    {"title": "Refactoring", "author": "Martin Fowler", "year": 1999, "genre": "technology",
     "tags": ["craft", "classic"]},
    {"title": "Dune", "author": "Frank Herbert", "year": 1965, "genre": "fiction",
     "tags": ["sci-fi", "classic"]},
    {"title": "The Hobbit", "author": "J. R. R. Tolkien", "year": 1937, "genre": "fantasy",
     "tags": ["classic"]},
    {"title": "A Brief History of Time", "author": "Stephen Hawking", "year": 1988,
     "genre": "science", "tags": ["physics"]},
    {"title": "The Name of the Rose", "author": "Umberto Eco", "year": 1980,
     "genre": "mystery", "tags": ["historical"]},
)


def seed(repository: BookRepository) -> None:
    for data in DEMO_BOOKS:
        repository.add(BookFields.model_validate(data))
