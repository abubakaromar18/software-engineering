"""Ports and commands of the Shipping application layer.

Ports are interfaces Shipping defines in its own language; adapters (the
carrier ACL, the catalogue) implement them. Commands are what the use cases
accept, whoever the caller is.
"""

from __future__ import annotations

from collections.abc import Sequence
from dataclasses import dataclass
from enum import Enum
from typing import Protocol

from ddd_contexts.shipping.domain.model import Address, Item, Parcel, Weight


class CarrierUnavailable(Exception):
    """Temporary carrier failure: try again later."""


class CarrierRejected(Exception):
    """The carrier refused the booking; a person needs to fix the data."""


class CarrierGateway(Protocol):
    @property
    def name(self) -> str: ...

    def book(self, destination: Address, parcels: Sequence[Parcel]) -> str:
        """Book a collection and return the tracking number."""
        ...

    def cancel(self, tracking_number: str) -> None: ...


class ParcelSpecCatalog(Protocol):
    def unit_weight(self, sku: str) -> Weight | None:
        """Shipping weight of one unit of ``sku``, or None if unknown."""
        ...


class TrackingStatus(Enum):
    DISPATCHED = "dispatched"
    DELIVERED = "delivered"
    EXCEPTION = "exception"


@dataclass(frozen=True)
class ScheduleShipment:
    order_ref: str
    destination: Address
    items: tuple[Item, ...]


@dataclass(frozen=True)
class CancelShipment:
    order_ref: str
    reason: str


@dataclass(frozen=True)
class CarrierUpdate:
    tracking_number: str
    status: TrackingStatus
    note: str = ""
