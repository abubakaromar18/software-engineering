"""Domain events of the Shipping context (internal, free to change)."""

from __future__ import annotations

from dataclasses import dataclass

from ddd_contexts.shared_kernel.domain import DomainEvent


@dataclass(frozen=True)
class ShipmentRequested(DomainEvent):
    shipment_id: str
    order_ref: str
    parcel_count: int
    total_grams: int


@dataclass(frozen=True)
class ShipmentBooked(DomainEvent):
    shipment_id: str
    order_ref: str
    carrier: str
    tracking_number: str


@dataclass(frozen=True)
class ShipmentDispatched(DomainEvent):
    shipment_id: str
    order_ref: str
    carrier: str
    tracking_number: str


@dataclass(frozen=True)
class ShipmentDelivered(DomainEvent):
    shipment_id: str
    order_ref: str


@dataclass(frozen=True)
class ShipmentCancelled(DomainEvent):
    shipment_id: str
    order_ref: str
    reason: str
    tracking_number: str | None


@dataclass(frozen=True)
class ShipmentDelayed(DomainEvent):
    shipment_id: str
    note: str
