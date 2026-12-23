"""Reacts to Ordering's integration events inside the Shipping context."""

from __future__ import annotations

from ddd_contexts.platform.messaging import Message, TranslationError
from ddd_contexts.platform.outbox import Inbox
from ddd_contexts.shared_kernel.domain import DomainError
from ddd_contexts.shipping.acl.ordering_translator import SUBSCRIBED_TYPES, OrderingTranslator
from ddd_contexts.shipping.application.ports import CancelShipment, ScheduleShipment
from ddd_contexts.shipping.application.service import CancelOutcome, ShippingService


class OrderingEventsSubscriber:
    message_types = SUBSCRIBED_TYPES

    def __init__(self, service: ShippingService, translator: OrderingTranslator, inbox: Inbox | None = None) -> None:
        self._service = service
        self._translator = translator
        self.inbox = inbox or Inbox()
        self.late_cancellations: list[str] = []

    def __call__(self, message: Message) -> None:
        # A DomainError here (for example an item heavier than any parcel)
        # will fail the same way on every retry, so it is poison too.
        self.inbox.process(message, self._handle, poison=(TranslationError, DomainError))

    def _handle(self, message: Message) -> None:
        command = self._translator.translate(message)
        match command:
            case ScheduleShipment():
                self._service.schedule(command)
            case CancelShipment():
                if self._service.cancel_for_order(command) is CancelOutcome.TOO_LATE:
                    self.late_cancellations.append(command.order_ref)
