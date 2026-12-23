"""Shipping's application service.

The carrier is a remote system, so its calls never happen inside a
transaction: we save our intent first, call the carrier, then save the
outcome in a second transaction. If saving the outcome fails, we cancel the
carrier booking (a compensating action) rather than leave an orphan.
"""

from __future__ import annotations

import logging
from collections.abc import Callable
from dataclasses import dataclass
from enum import Enum

from ddd_contexts.platform.persistence import AggregateNotFound, UnitOfWork
from ddd_contexts.shared_kernel.domain import DomainError
from ddd_contexts.shipping.application.ports import (
    CancelShipment,
    CarrierGateway,
    CarrierRejected,
    CarrierUnavailable,
    CarrierUpdate,
    ScheduleShipment,
    TrackingStatus,
)
from ddd_contexts.shipping.domain.model import Shipment, ShipmentStatus, Weight

log = logging.getLogger(__name__)

ShipmentUnitOfWork = Callable[[], UnitOfWork[Shipment]]


class CancelOutcome(Enum):
    CANCELLED = "cancelled"
    NOT_FOUND = "not_found"
    TOO_LATE = "too_late"


@dataclass(frozen=True)
class ShipmentView:
    shipment_id: str
    order_ref: str
    status: str
    parcel_weights: tuple[str, ...]
    carrier: str | None
    tracking_number: str | None
    notes: tuple[str, ...]


class ShippingService:
    def __init__(self, unit_of_work: ShipmentUnitOfWork, carrier: CarrierGateway, max_parcel_weight: Weight) -> None:
        self._uow = unit_of_work
        self._carrier = carrier
        self._max_parcel_weight = max_parcel_weight

    def schedule(self, command: ScheduleShipment) -> str:
        """Create the shipment for an order (once) and try to book it."""
        with self._uow() as uow:
            existing = uow.find_one(lambda s: s.order_ref == command.order_ref)
            if existing is not None:
                return existing.id
            shipment = Shipment.request(command.order_ref, command.destination, command.items, self._max_parcel_weight)
            uow.add(shipment)
            uow.commit()
        self._try_book(shipment.id)
        return shipment.id

    def book_pending(self) -> int:
        """Retry booking every shipment still waiting for a carrier."""
        with self._uow() as uow:
            pending = [s.id for s in uow.find(lambda s: s.status is ShipmentStatus.REQUESTED)]
        return sum(self._try_book(shipment_id) for shipment_id in pending)

    def apply_carrier_update(self, update: CarrierUpdate) -> None:
        with self._uow() as uow:
            shipment = uow.find_one(lambda s: s.tracking_number == update.tracking_number)
            if shipment is None:
                raise AggregateNotFound(f"no shipment with tracking number {update.tracking_number}")
            match update.status:
                case TrackingStatus.DISPATCHED if not shipment.has_reached(ShipmentStatus.DISPATCHED):
                    shipment.dispatch()
                case TrackingStatus.DELIVERED if not shipment.has_reached(ShipmentStatus.DELIVERED):
                    shipment.deliver()
                case TrackingStatus.EXCEPTION:
                    shipment.note_problem(f"carrier exception: {update.note or 'no details'}")
                case _:
                    log.info("ignoring repeated %s scan for %s", update.status.value, update.tracking_number)
            uow.commit()

    def cancel_for_order(self, command: CancelShipment) -> CancelOutcome:
        with self._uow() as uow:
            shipment = uow.find_one(lambda s: s.order_ref == command.order_ref)
            if shipment is None:
                return CancelOutcome.NOT_FOUND
            if not shipment.can_be_cancelled:
                log.warning("order %s cancelled after shipment was %s", command.order_ref, shipment.status.value)
                return CancelOutcome.TOO_LATE
            shipment.cancel(command.reason)
            tracking_number = shipment.tracking_number
            uow.commit()
        if tracking_number is not None:
            self._void_booking(tracking_number)
        return CancelOutcome.CANCELLED

    def find_by_order(self, order_ref: str) -> ShipmentView | None:
        with self._uow() as uow:
            shipment = uow.find_one(lambda s: s.order_ref == order_ref)
            if shipment is None:
                return None
            return ShipmentView(
                shipment_id=shipment.id,
                order_ref=shipment.order_ref,
                status=shipment.status.value,
                parcel_weights=tuple(str(p.weight) for p in shipment.parcels),
                carrier=shipment.carrier,
                tracking_number=shipment.tracking_number,
                notes=tuple(shipment.notes),
            )

    def _try_book(self, shipment_id: str) -> bool:
        with self._uow() as uow:
            shipment = uow.get(shipment_id)
            destination, parcels = shipment.destination, shipment.parcels

        try:
            tracking_number = self._carrier.book(destination, parcels)
        except CarrierUnavailable as exc:
            log.warning("carrier unavailable for %s, will retry: %s", shipment_id, exc)
            return False
        except CarrierRejected as exc:
            with self._uow() as uow:
                uow.get(shipment_id).note_problem(f"booking rejected: {exc}")
                uow.commit()
            return False

        try:
            with self._uow() as uow:
                uow.get(shipment_id).book(self._carrier.name, tracking_number)
                uow.commit()
        except DomainError:
            # The shipment changed while we were talking to the carrier
            # (for example it was cancelled). Undo the remote side effect.
            log.warning("discarding booking %s for %s", tracking_number, shipment_id)
            self._void_booking(tracking_number)
            return False
        return True

    def _void_booking(self, tracking_number: str) -> None:
        try:
            self._carrier.cancel(tracking_number)
        except (CarrierUnavailable, CarrierRejected) as exc:
            log.error("could not void carrier booking %s: %s", tracking_number, exc)
