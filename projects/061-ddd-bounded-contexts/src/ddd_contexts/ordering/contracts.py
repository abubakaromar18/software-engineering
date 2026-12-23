"""Ordering's published language: the integration events it promises to emit.

This module is the context's public API. Its payloads are plain JSON, named
and versioned, and documented here. Changing a field means publishing a new
version (``.v2``) next to the old one, never editing ``.v1`` in place.

    ordering.order_placed.v1
        order_id: str, customer_id: str, placed_at: ISO-8601 str
        ship_to: {recipient, street, city, postal_code, country}
        lines: [{sku: str, quantity: int}]
        total: {amount: decimal str, currency: str}

    ordering.order_cancelled.v1
        order_id: str, reason: str
"""

from __future__ import annotations

from ddd_contexts.ordering.domain.events import OrderCancelled, OrderPlaced
from ddd_contexts.platform.messaging import Message
from ddd_contexts.shared_kernel.domain import DomainEvent

ORDER_PLACED_V1 = "ordering.order_placed.v1"
ORDER_CANCELLED_V1 = "ordering.order_cancelled.v1"


def to_integration_message(event: DomainEvent) -> Message | None:
    """Publish the events other contexts care about; keep the rest private."""
    match event:
        case OrderPlaced():
            payload: dict[str, object] = {
                "order_id": event.order_id,
                "customer_id": event.customer_id,
                "placed_at": event.occurred_at.isoformat(),
                "ship_to": {
                    "recipient": event.ship_to.recipient,
                    "street": event.ship_to.street,
                    "city": event.ship_to.city,
                    "postal_code": event.ship_to.postal_code,
                    "country": event.ship_to.country,
                },
                "lines": [{"sku": line.sku.value, "quantity": line.quantity} for line in event.lines],
                "total": {"amount": f"{event.total.amount:.2f}", "currency": event.total.currency},
            }
            return _message(event, ORDER_PLACED_V1, payload)
        case OrderCancelled(was_placed=True):
            # Drafts were never announced, so their cancellation is private too.
            return _message(event, ORDER_CANCELLED_V1, {"order_id": event.order_id, "reason": event.reason})
        case _:
            return None


def _message(event: DomainEvent, message_type: str, payload: dict[str, object]) -> Message:
    # Reusing the event id makes the message id stable across redeliveries.
    return Message(
        message_id=event.event_id,
        type=message_type,
        occurred_at=event.occurred_at.isoformat(),
        payload=payload,
    )
