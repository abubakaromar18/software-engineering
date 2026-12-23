"""Transactional outbox, relay and idempotent inbox.

The outbox is written in the same transaction as the aggregate, so a state
change and the message announcing it are saved together or not at all. The
relay publishes later, which gives at-least-once delivery. The inbox on the
consuming side turns at-least-once into effectively-once.
"""

from __future__ import annotations

import logging
from collections import deque
from collections.abc import Callable, Iterable

from ddd_contexts.platform.messaging import InMemoryMessageBus, Message

log = logging.getLogger(__name__)


class Outbox:
    """Ordered queue of messages waiting to be published."""

    def __init__(self) -> None:
        self._pending: deque[Message] = deque()
        self._published: list[Message] = []

    def add(self, messages: Iterable[Message]) -> None:
        self._pending.extend(messages)

    def peek(self) -> Message | None:
        return self._pending[0] if self._pending else None

    def mark_published(self, message: Message) -> None:
        if not self._pending or self._pending[0] is not message:
            raise RuntimeError("only the head of the outbox can be marked published")
        self._published.append(self._pending.popleft())

    @property
    def pending(self) -> tuple[Message, ...]:
        return tuple(self._pending)

    @property
    def published(self) -> tuple[Message, ...]:
        return tuple(self._published)


class OutboxRelay:
    """Moves messages from an outbox to the bus, in order.

    Publishing stops at the first failure so that messages from one context
    are never reordered (an ``order_cancelled`` must not overtake the
    ``order_placed`` it refers to).
    """

    def __init__(self, outbox: Outbox, bus: InMemoryMessageBus) -> None:
        self._outbox = outbox
        self._bus = bus
        self.last_error: Exception | None = None

    def flush(self) -> int:
        """Publish everything that can be published; return how many were sent."""
        sent = 0
        while (message := self._outbox.peek()) is not None:
            try:
                self._bus.publish(message)
            # Any subscriber failure must leave the message in the outbox.
            except Exception as exc:  # noqa: BLE001
                self.last_error = exc
                log.warning("publishing %s failed, will retry: %s", message.type, exc)
                break
            self._outbox.mark_published(message)
            sent += 1
        else:
            self.last_error = None
        return sent


class Inbox:
    """Remembers which messages a consumer has handled.

    A message is marked as processed only after its handler succeeds, so a
    crash midway leads to a retry rather than a lost message. Messages that
    raise one of the ``poison`` exceptions are parked in ``dead_letters``.
    """

    def __init__(self) -> None:
        self._processed: set[str] = set()
        self.dead_letters: list[tuple[Message, str]] = []

    def has_processed(self, message_id: str) -> bool:
        return message_id in self._processed

    def process(
        self,
        message: Message,
        handler: Callable[[Message], None],
        *,
        poison: tuple[type[Exception], ...] = (),
    ) -> bool:
        """Run ``handler`` unless this message was seen before. Return True if it ran."""
        if message.message_id in self._processed:
            log.info("skipping duplicate %s %s", message.type, message.message_id)
            return False
        try:
            handler(message)
        except poison as exc:
            log.error("dead-lettering %s %s: %s", message.type, message.message_id, exc)
            self.dead_letters.append((message, str(exc)))
            self._processed.add(message.message_id)
            return False
        self._processed.add(message.message_id)
        return True
