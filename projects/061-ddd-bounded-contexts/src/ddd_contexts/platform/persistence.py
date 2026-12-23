"""In-memory persistence with real-database semantics.

The store keeps deep copies, so code outside a unit of work can never change
saved state by accident. The unit of work gives each command an atomic
transaction: optimistic version checks, aggregate writes and outbox entries
succeed together or not at all.
"""

from __future__ import annotations

import copy
from collections.abc import Callable
from types import TracebackType
from typing import Protocol, Self

from ddd_contexts.platform.messaging import Message
from ddd_contexts.platform.outbox import Outbox
from ddd_contexts.shared_kernel.domain import AggregateRoot, DomainEvent

EventTranslator = Callable[[DomainEvent], Message | None]
"""Maps a domain event to its public integration message, or None if internal."""


class AggregateNotFound(LookupError):
    """No aggregate with the requested identity exists."""


class ConcurrencyConflict(RuntimeError):
    """Someone else saved the aggregate after we loaded it."""


class InMemoryAggregateStore[A: AggregateRoot]:
    def __init__(self) -> None:
        self._rows: dict[str, A] = {}

    def load(self, aggregate_id: str) -> A | None:
        row = self._rows.get(aggregate_id)
        return copy.deepcopy(row) if row is not None else None

    def find(self, predicate: Callable[[A], bool]) -> list[A]:
        return [copy.deepcopy(row) for row in self._rows.values() if predicate(row)]

    def check_version(self, aggregate: A, expected_version: int) -> None:
        current = self._rows.get(aggregate.id)
        actual = current.version if current is not None else 0
        if actual != expected_version:
            raise ConcurrencyConflict(
                f"{type(aggregate).__name__} {aggregate.id}: expected version {expected_version}, found {actual}"
            )

    def put(self, aggregate: A) -> None:
        self._rows[aggregate.id] = copy.deepcopy(aggregate)

    def __len__(self) -> int:
        return len(self._rows)


class UnitOfWork[A: AggregateRoot](Protocol):
    """Port used by application services. One command, one transaction."""

    def __enter__(self) -> Self: ...

    def __exit__(
        self,
        exc_type: type[BaseException] | None,
        exc: BaseException | None,
        tb: TracebackType | None,
    ) -> None: ...

    def get(self, aggregate_id: str) -> A: ...

    def find_one(self, predicate: Callable[[A], bool]) -> A | None: ...

    def find(self, predicate: Callable[[A], bool]) -> list[A]: ...

    def add(self, aggregate: A) -> None: ...

    def commit(self) -> None: ...


class InMemoryUnitOfWork[A: AggregateRoot]:
    """Tracks loaded aggregates and saves them with their outbox messages.

    Leaving the ``with`` block without calling :meth:`commit` discards every
    change, which is the rollback.
    """

    def __init__(self, store: InMemoryAggregateStore[A], outbox: Outbox, translate: EventTranslator) -> None:
        self._store = store
        self._outbox = outbox
        self._translate = translate
        self._tracked: dict[str, tuple[A, int]] = {}

    def __enter__(self) -> Self:
        self._tracked = {}
        return self

    def __exit__(
        self,
        exc_type: type[BaseException] | None,
        exc: BaseException | None,
        tb: TracebackType | None,
    ) -> None:
        self._tracked = {}

    def _track(self, aggregate: A) -> A:
        self._tracked.setdefault(aggregate.id, (aggregate, aggregate.version))
        return self._tracked[aggregate.id][0]

    def get(self, aggregate_id: str) -> A:
        if aggregate_id in self._tracked:
            return self._tracked[aggregate_id][0]
        aggregate = self._store.load(aggregate_id)
        if aggregate is None:
            raise AggregateNotFound(aggregate_id)
        return self._track(aggregate)

    def find(self, predicate: Callable[[A], bool]) -> list[A]:
        return [self._track(aggregate) for aggregate in self._store.find(predicate)]

    def find_one(self, predicate: Callable[[A], bool]) -> A | None:
        matches = self.find(predicate)
        if len(matches) > 1:
            raise LookupError(f"expected at most one match, found {len(matches)}")
        return matches[0] if matches else None

    def add(self, aggregate: A) -> None:
        if aggregate.id in self._tracked or self._store.load(aggregate.id) is not None:
            raise ConcurrencyConflict(f"{aggregate.id} already exists")
        self._track(aggregate)

    def commit(self) -> None:
        # Check every version before writing anything, so a conflict leaves
        # the store untouched.
        for aggregate, expected in self._tracked.values():
            self._store.check_version(aggregate, expected)

        messages: list[Message] = []
        for aggregate, expected in self._tracked.values():
            events = aggregate.pull_events()
            if not events:  # every state change records an event; none means unchanged
                continue
            aggregate.version = expected + 1
            self._store.put(aggregate)
            messages.extend(m for e in events if (m := self._translate(e)) is not None)

        self._outbox.add(messages)
        self._tracked = {}
