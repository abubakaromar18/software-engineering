"""Building blocks shared by every bounded context.

The shared kernel is deliberately tiny. Only concepts that both contexts use
without negotiation belong here: what an aggregate root is, what a domain
event is and how a broken business rule is reported. Business vocabulary
(orders, shipments, addresses, money) does NOT live here; each context owns
its own model of those words.
"""

from __future__ import annotations

import uuid
from dataclasses import dataclass, field
from datetime import UTC, datetime


class DomainError(Exception):
    """A business rule was violated. Retrying the same request will not help."""


def _new_event_id() -> str:
    return str(uuid.uuid4())


def _utc_now() -> datetime:
    return datetime.now(UTC)


@dataclass(frozen=True, kw_only=True)
class DomainEvent:
    """Something meaningful that happened inside one bounded context.

    The identity fields are keyword-only so subclasses can declare their own
    positional fields first.
    """

    event_id: str = field(default_factory=_new_event_id)
    occurred_at: datetime = field(default_factory=_utc_now)


class AggregateRoot:
    """Consistency boundary: every change goes through the root, and each
    change records the domain event that describes it.

    ``version`` is owned by persistence and used for optimistic concurrency.
    """

    def __init__(self, aggregate_id: str) -> None:
        if not aggregate_id:
            raise DomainError("aggregate id must not be empty")
        self.id = aggregate_id
        self.version = 0
        self._pending_events: list[DomainEvent] = []

    def _record(self, event: DomainEvent) -> None:
        self._pending_events.append(event)

    def pull_events(self) -> list[DomainEvent]:
        """Hand over (and forget) the events recorded since the last pull."""
        events, self._pending_events = self._pending_events, []
        return events
