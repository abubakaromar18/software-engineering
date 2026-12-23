"""Reacts to Shipping's integration events inside the Ordering context."""

from __future__ import annotations

import logging

from ddd_contexts.ordering.acl.shipping_translator import (
    SUBSCRIBED_TYPES,
    MarkOrderDelivered,
    MarkOrderShipped,
    translate,
)
from ddd_contexts.ordering.application.service import OrderingService
from ddd_contexts.platform.messaging import Message, TranslationError
from ddd_contexts.platform.outbox import Inbox
from ddd_contexts.platform.persistence import AggregateNotFound
from ddd_contexts.shared_kernel.domain import DomainError

log = logging.getLogger(__name__)


class ShippingEventsSubscriber:
    """Idempotent consumer: inbox, then ACL translation, then the use case."""

    message_types = SUBSCRIBED_TYPES

    def __init__(self, service: OrderingService, inbox: Inbox | None = None) -> None:
        self._service = service
        self.inbox = inbox or Inbox()
        self.conflicts: list[tuple[str, str]] = []

    def __call__(self, message: Message) -> None:
        self.inbox.process(message, self._handle, poison=(TranslationError,))

    def _handle(self, message: Message) -> None:
        command = translate(message)
        try:
            match command:
                case MarkOrderShipped():
                    self._service.mark_shipped(command.order_id, command.tracking_number)
                case MarkOrderDelivered():
                    self._service.mark_delivered(command.order_id)
        except (DomainError, AggregateNotFound) as exc:
            # The contexts are only eventually consistent. For example a
            # customer can cancel while the parcel is already on the truck.
            # That is a business conflict for a person to resolve (refund or
            # return), not a technical failure to retry, so record it.
            log.warning("conflict handling %s: %s", message.type, exc)
            self.conflicts.append((command.order_id, str(exc)))
