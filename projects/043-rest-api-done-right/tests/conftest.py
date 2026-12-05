from __future__ import annotations

import itertools
from datetime import datetime, timedelta, timezone
from typing import Any, Callable

import pytest
from fastapi.testclient import TestClient

from bookshelf.app import create_app
from bookshelf.config import Settings
from bookshelf.repository import InMemoryBookRepository

MERGE_PATCH = "application/merge-patch+json"


class TickingClock:
    """Deterministic clock: each call advances one second."""

    def __init__(self) -> None:
        self._now = datetime(2026, 1, 1, tzinfo=timezone.utc)

    def __call__(self) -> datetime:
        self._now += timedelta(seconds=1)
        return self._now


@pytest.fixture
def repository() -> InMemoryBookRepository:
    ids = (f"book-{n:03d}" for n in itertools.count(1))
    return InMemoryBookRepository(clock=TickingClock(), id_factory=lambda: next(ids))


@pytest.fixture
def settings() -> Settings:
    return Settings(default_page_size=5, max_page_size=50)


@pytest.fixture
def client(settings: Settings, repository: InMemoryBookRepository) -> TestClient:
    return TestClient(create_app(settings, repository))


def book_payload(**overrides: Any) -> dict[str, Any]:
    payload: dict[str, Any] = {
        "title": "Refactoring",
        "author": "Martin Fowler",
        "year": 1999,
        "genre": "technology",
        "tags": ["craft"],
    }
    payload.update(overrides)
    return payload


@pytest.fixture
def make_book(client: TestClient) -> Callable[..., dict[str, Any]]:
    def _make(**overrides: Any) -> dict[str, Any]:
        response = client.post("/v1/books", json=book_payload(**overrides))
        assert response.status_code == 201, response.text
        return response.json()

    return _make
