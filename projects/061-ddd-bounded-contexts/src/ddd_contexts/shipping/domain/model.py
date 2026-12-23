"""Shipping's model: physical goods, parcels and their journey.

A shipment here is a logistics job. It has no idea what anything cost or who
the customer is; it knows weights, destinations and carrier tracking numbers.
The same real-world "order" therefore has a different model in each context.
"""

from __future__ import annotations

import re
import uuid
from collections import Counter
from collections.abc import Sequence
from dataclasses import dataclass, field
from decimal import Decimal
from enum import Enum

from ddd_contexts.shared_kernel.domain import AggregateRoot, DomainError
from ddd_contexts.shipping.domain.events import (
    ShipmentBooked,
    ShipmentCancelled,
    ShipmentDelayed,
    ShipmentDelivered,
    ShipmentDispatched,
    ShipmentRequested,
)


@dataclass(frozen=True, order=True)
class Weight:
    grams: int

    def __post_init__(self) -> None:
        if not isinstance(self.grams, int) or self.grams < 0:
            raise DomainError(f"weight must be a non-negative whole number of grams, got {self.grams!r}")

    def __add__(self, other: Weight) -> Weight:
        return Weight(self.grams + other.grams)

    @property
    def kilograms(self) -> Decimal:
        return Decimal(self.grams) / 1000

    def __str__(self) -> str:
        return f"{self.kilograms:.3f} kg"


@dataclass(frozen=True)
class Address:
    """A destination in the shape couriers need: up to three address lines."""

    name: str
    lines: tuple[str, ...]
    city: str
    postcode: str
    country_code: str

    def __post_init__(self) -> None:
        if not self.name.strip() or not self.city.strip() or not self.postcode.strip():
            raise DomainError("name, city and postcode are required")
        if not 1 <= len(self.lines) <= 3 or any(not line.strip() for line in self.lines):
            raise DomainError("an address needs one to three non-empty lines")
        if not re.fullmatch(r"[A-Z]{2}", self.country_code):
            raise DomainError(f"invalid country code {self.country_code!r}")


@dataclass(frozen=True)
class Item:
    """A physical thing to move: Shipping's view of a product."""

    sku: str
    unit_weight: Weight
    quantity: int

    def __post_init__(self) -> None:
        if not self.sku:
            raise DomainError("item SKU is required")
        if self.unit_weight.grams <= 0:
            raise DomainError(f"{self.sku} must weigh something")
        if self.quantity <= 0:
            raise DomainError(f"{self.sku} quantity must be positive")


@dataclass(frozen=True)
class Parcel:
    contents: tuple[tuple[str, int], ...]
    weight: Weight


@dataclass
class _OpenParcel:
    grams: int = 0
    contents: Counter[str] = field(default_factory=Counter)


def pack(items: Sequence[Item], max_weight: Weight) -> tuple[Parcel, ...]:
    """Split items into as few parcels as possible under ``max_weight``.

    First-fit decreasing: place the heaviest units first, each into the first
    parcel with room. It is a well-known approximation for bin packing that
    never uses more than 11/9 of the optimal number of parcels (plus a small
    constant), which is good enough for real carriers.
    """
    units = sorted(
        ((item.sku, item.unit_weight.grams) for item in items for _ in range(item.quantity)),
        key=lambda unit: unit[1],
        reverse=True,
    )
    if not units:
        raise DomainError("nothing to ship")

    parcels: list[_OpenParcel] = []
    for sku, grams in units:
        if grams > max_weight.grams:
            raise DomainError(f"{sku} weighs {Weight(grams)}, over the {max_weight} parcel limit")
        target = next((p for p in parcels if p.grams + grams <= max_weight.grams), None)
        if target is None:
            target = _OpenParcel()
            parcels.append(target)
        target.grams += grams
        target.contents[sku] += 1

    return tuple(Parcel(tuple(sorted(p.contents.items())), Weight(p.grams)) for p in parcels)


class ShipmentStatus(Enum):
    REQUESTED = "requested"
    BOOKED = "booked"
    DISPATCHED = "dispatched"
    DELIVERED = "delivered"
    CANCELLED = "cancelled"


_LIFECYCLE = (
    ShipmentStatus.REQUESTED,
    ShipmentStatus.BOOKED,
    ShipmentStatus.DISPATCHED,
    ShipmentStatus.DELIVERED,
)


class Shipment(AggregateRoot):
    """Aggregate root for moving one order's goods to one destination.

    Lifecycle: requested -> booked -> dispatched -> delivered, with
    cancellation possible only before the goods leave the warehouse.
    """

    def __init__(self, shipment_id: str, order_ref: str, destination: Address, parcels: tuple[Parcel, ...]) -> None:
        super().__init__(shipment_id)
        self.order_ref = order_ref
        self.destination = destination
        self.parcels = parcels
        self.status = ShipmentStatus.REQUESTED
        self.carrier: str | None = None
        self.tracking_number: str | None = None
        self.notes: list[str] = []

    @classmethod
    def request(
        cls,
        order_ref: str,
        destination: Address,
        items: Sequence[Item],
        max_parcel_weight: Weight,
        shipment_id: str | None = None,
    ) -> Shipment:
        if not order_ref:
            raise DomainError("order reference is required")
        parcels = pack(items, max_parcel_weight)
        shipment = cls(shipment_id or f"shp-{uuid.uuid4().hex[:12]}", order_ref, destination, parcels)
        shipment._record(
            ShipmentRequested(
                shipment_id=shipment.id,
                order_ref=order_ref,
                parcel_count=len(parcels),
                total_grams=shipment.total_weight.grams,
            )
        )
        return shipment

    @property
    def total_weight(self) -> Weight:
        return sum((p.weight for p in self.parcels), Weight(0))

    @property
    def can_be_cancelled(self) -> bool:
        return self.status in (ShipmentStatus.REQUESTED, ShipmentStatus.BOOKED)

    def has_reached(self, status: ShipmentStatus) -> bool:
        """True if the shipment is at or beyond ``status`` in its lifecycle."""
        if self.status is ShipmentStatus.CANCELLED or status is ShipmentStatus.CANCELLED:
            return self.status is status
        return _LIFECYCLE.index(self.status) >= _LIFECYCLE.index(status)

    def book(self, carrier: str, tracking_number: str) -> None:
        self._require(ShipmentStatus.REQUESTED, "book")
        if not carrier or not tracking_number:
            raise DomainError("carrier and tracking number are required")
        self.status = ShipmentStatus.BOOKED
        self.carrier = carrier
        self.tracking_number = tracking_number
        self._record(
            ShipmentBooked(
                shipment_id=self.id, order_ref=self.order_ref, carrier=carrier, tracking_number=tracking_number
            )
        )

    def dispatch(self) -> None:
        self._require(ShipmentStatus.BOOKED, "dispatch")
        assert self.tracking_number is not None and self.carrier is not None  # guaranteed by book()
        self.status = ShipmentStatus.DISPATCHED
        self._record(
            ShipmentDispatched(
                shipment_id=self.id,
                order_ref=self.order_ref,
                carrier=self.carrier,
                tracking_number=self.tracking_number,
            )
        )

    def deliver(self) -> None:
        # Carriers sometimes skip the pick-up scan. A delivery proves the
        # parcel left, so record the dispatch first to keep the history whole.
        if self.status is ShipmentStatus.BOOKED:
            self.dispatch()
        self._require(ShipmentStatus.DISPATCHED, "deliver")
        self.status = ShipmentStatus.DELIVERED
        self._record(ShipmentDelivered(shipment_id=self.id, order_ref=self.order_ref))

    def cancel(self, reason: str) -> None:
        if not self.can_be_cancelled:
            raise DomainError(f"shipment {self.id} is {self.status.value} and can no longer be cancelled")
        self.status = ShipmentStatus.CANCELLED
        self._record(
            ShipmentCancelled(
                shipment_id=self.id, order_ref=self.order_ref, reason=reason, tracking_number=self.tracking_number
            )
        )

    def note_problem(self, note: str) -> None:
        """Record a carrier exception or booking problem for a person to look at."""
        if self.status in (ShipmentStatus.DELIVERED, ShipmentStatus.CANCELLED):
            raise DomainError(f"shipment {self.id} is closed")
        self.notes.append(note)
        self._record(ShipmentDelayed(shipment_id=self.id, note=note))

    def _require(self, status: ShipmentStatus, action: str) -> None:
        if self.status is not status:
            raise DomainError(f"cannot {action} shipment {self.id}: it is {self.status.value}")
