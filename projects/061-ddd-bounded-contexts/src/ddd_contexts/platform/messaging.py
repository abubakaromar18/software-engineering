"""Integration messaging: the only channel between bounded contexts.

A :class:`Message` carries plain JSON-compatible data, never domain objects.
The bus serialises every message to JSON and hands each subscriber a fresh
copy, which proves the boundary is data-only, the same as a real broker.
"""

from __future__ import annotations

import json
import logging
from collections import defaultdict
from collections.abc import Callable, Mapping
from dataclasses import dataclass
from typing import Any

log = logging.getLogger(__name__)


class TranslationError(ValueError):
    """An integration message cannot be turned into the receiver's model.

    Redelivering it will fail the same way, so consumers dead-letter it
    instead of retrying forever (a "poison message").
    """


@dataclass(frozen=True)
class Message:
    """Envelope for an integration event.

    ``type`` names the schema and its version, for example
    ``ordering.order_placed.v1``. A breaking change gets a new version and
    both versions are published while consumers migrate.
    """

    message_id: str
    type: str
    occurred_at: str
    payload: Mapping[str, Any]

    def to_json(self) -> str:
        return json.dumps(
            {
                "message_id": self.message_id,
                "type": self.type,
                "occurred_at": self.occurred_at,
                "payload": self.payload,
            },
            sort_keys=True,
        )

    @classmethod
    def from_json(cls, raw: str) -> Message:
        data = json.loads(raw)
        return cls(
            message_id=data["message_id"],
            type=data["type"],
            occurred_at=data["occurred_at"],
            payload=data["payload"],
        )


Handler = Callable[[Message], None]


class InMemoryMessageBus:
    """Synchronous publish/subscribe bus keyed by message type.

    If a subscriber raises, the exception reaches the publisher (the outbox
    relay), which keeps the message and redelivers it later. Subscribers that
    already succeeded will see it again, so they must be idempotent.
    """

    def __init__(self) -> None:
        self._subscribers: dict[str, list[Handler]] = defaultdict(list)

    def subscribe(self, message_type: str, handler: Handler) -> None:
        self._subscribers[message_type].append(handler)

    def publish(self, message: Message) -> None:
        wire = message.to_json()
        handlers = self._subscribers.get(message.type, [])
        log.debug("publishing %s to %d subscriber(s)", message.type, len(handlers))
        for handler in list(handlers):
            handler(Message.from_json(wire))


def require[T](payload: Mapping[str, Any], key: str, kind: type[T]) -> T:
    """Read a mandatory, correctly typed field from a message payload."""
    if key not in payload:
        raise TranslationError(f"missing field {key!r}")
    value = payload[key]
    # bool is a subclass of int, but True is never a valid quantity.
    if not isinstance(value, kind) or (kind is int and isinstance(value, bool)):
        raise TranslationError(f"field {key!r} must be {kind.__name__}, got {type(value).__name__}")
    return value
