"""Shipping's published language.

shipping.shipment_dispatched.v1
    shipment_id: str, order_ref: str, carrier: str, tracking_number: str

shipping.shipment_delivered.v1
    shipment_id: str, order_ref: str
"""

from __future__ import annotations

from ddd_contexts.platform.messaging import Message
from ddd_contexts.shared_kernel.domain import DomainEvent
from ddd_contexts.shipping.domain.events import ShipmentDelivered, ShipmentDispatched

SHIPMENT_DISPATCHED_V1 = "shipping.shipment_dispatched.v1"
SHIPMENT_DELIVERED_V1 = "shipping.shipment_delivered.v1"


def to_integration_message(event: DomainEvent) -> Message | None:
    match event:
        case ShipmentDispatched():
            message_type = SHIPMENT_DISPATCHED_V1
            payload: dict[str, object] = {
                "shipment_id": event.shipment_id,
                "order_ref": event.order_ref,
                "carrier": event.carrier,
                "tracking_number": event.tracking_number,
            }
        case ShipmentDelivered():
            message_type = SHIPMENT_DELIVERED_V1
            payload = {"shipment_id": event.shipment_id, "order_ref": event.order_ref}
        case _:
            return None
    return Message(
        message_id=event.event_id,
        type=message_type,
        occurred_at=event.occurred_at.isoformat(),
        payload=payload,
    )
