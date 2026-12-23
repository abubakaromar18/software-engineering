"""Anti-corruption layer: Shipping's published language -> Ordering commands.

Shipping says "shipment", "order_ref" and "tracking_number". Ordering only
needs to know that an order left the warehouse or reached the customer. This
module is the single place that knows Shipping's schema; nothing here
imports Shipping's code, only its documented message format.
"""

from __future__ import annotations

from dataclasses import dataclass

from ddd_contexts.platform.messaging import Message, TranslationError, require

SHIPMENT_DISPATCHED_V1 = "shipping.shipment_dispatched.v1"
SHIPMENT_DELIVERED_V1 = "shipping.shipment_delivered.v1"
SUBSCRIBED_TYPES = (SHIPMENT_DISPATCHED_V1, SHIPMENT_DELIVERED_V1)


@dataclass(frozen=True)
class MarkOrderShipped:
    order_id: str
    tracking_number: str


@dataclass(frozen=True)
class MarkOrderDelivered:
    order_id: str


ShippingCommand = MarkOrderShipped | MarkOrderDelivered


def translate(message: Message) -> ShippingCommand:
    payload = message.payload
    if message.type == SHIPMENT_DISPATCHED_V1:
        return MarkOrderShipped(
            order_id=require(payload, "order_ref", str),
            tracking_number=require(payload, "tracking_number", str),
        )
    if message.type == SHIPMENT_DELIVERED_V1:
        return MarkOrderDelivered(order_id=require(payload, "order_ref", str))
    raise TranslationError(f"Ordering does not understand {message.type!r}")
