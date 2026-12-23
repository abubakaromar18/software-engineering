"""End-to-end flows across both contexts, wired by the composition root."""

from __future__ import annotations

from collections.abc import Callable

import pytest

from ddd_contexts.bootstrap import Settings, System, build_system
from ddd_contexts.shared_kernel.domain import DomainError

PlaceOrder = Callable[..., str]


def shipment_of(system: System, order_id: str):  # type: ignore[no-untyped-def]
    shipment = system.shipping.find_by_order(order_id)
    assert shipment is not None
    return shipment


def test_order_to_delivery(system: System, place_order: PlaceOrder) -> None:
    order_id = place_order(("KETTLE-03", 2, "39.90"), ("DUMBBELL-10", 2, "24.50"))
    assert system.shipping.find_by_order(order_id) is None  # nothing happens until the relay runs

    system.pump()
    shipment = shipment_of(system, order_id)
    assert shipment.status == "booked"
    assert shipment.parcel_weights == ("20.000 kg", "3.600 kg")
    assert system.ordering.get_order(order_id).status == "placed"

    ref = shipment.tracking_number
    assert ref is not None
    system.carrier_webhook(system.carrier_api.scan(ref, "PU"))
    system.pump()
    order = system.ordering.get_order(order_id)
    assert (order.status, order.tracking_number) == ("shipped", ref)

    system.carrier_webhook(system.carrier_api.scan(ref, "DLV"))
    system.pump()
    assert system.ordering.get_order(order_id).status == "delivered"
    assert shipment_of(system, order_id).status == "delivered"


def test_redelivered_message_is_processed_once(system: System, place_order: PlaceOrder) -> None:
    order_id = place_order()
    system.pump()
    placed = system.ordering_outbox.published[0]
    system.bus.publish(placed)
    system.bus.publish(placed)
    assert len(system.carrier_api.consignments) == 1
    assert shipment_of(system, order_id).status == "booked"


def test_duplicate_carrier_scans_are_harmless(system: System, place_order: PlaceOrder) -> None:
    order_id = place_order()
    system.pump()
    ref = shipment_of(system, order_id).tracking_number
    assert ref is not None
    for _ in range(3):
        system.carrier_webhook(system.carrier_api.scan(ref, "PU"))
    system.pump()
    assert [m.type for m in system.shipping_outbox.published] == ["shipping.shipment_dispatched.v1"]
    assert system.ordering_subscriber.conflicts == []


def test_cancel_before_dispatch_voids_carrier_booking(system: System, place_order: PlaceOrder) -> None:
    order_id = place_order()
    system.pump()
    ref = shipment_of(system, order_id).tracking_number
    assert ref is not None

    system.ordering.cancel_order(order_id, "customer request")
    system.pump()
    assert shipment_of(system, order_id).status == "cancelled"
    assert system.carrier_api.consignments[ref].state == "VOID"


def test_cancellation_race_is_surfaced_not_crashed(system: System, place_order: PlaceOrder) -> None:
    order_id = place_order()
    system.pump()
    ref = shipment_of(system, order_id).tracking_number
    assert ref is not None

    # The parcel is picked up and the customer cancels before either context
    # has heard about the other's change.
    system.carrier_webhook(system.carrier_api.scan(ref, "PU"))
    system.ordering.cancel_order(order_id, "changed my mind")
    system.pump()

    assert system.ordering.get_order(order_id).status == "cancelled"
    assert shipment_of(system, order_id).status == "dispatched"
    assert system.shipping_subscriber.late_cancellations == [order_id]
    assert [c[0] for c in system.ordering_subscriber.conflicts] == [order_id]


def test_carrier_outage_is_retried(place_order: PlaceOrder, system: System) -> None:
    system.carrier_api.online = False
    order_id = place_order()
    system.pump()
    assert shipment_of(system, order_id).status == "requested"

    system.carrier_api.online = True
    assert system.shipping.book_pending() == 1
    assert shipment_of(system, order_id).status == "booked"


def test_carrier_rejection_needs_attention(delivery_address) -> None:  # type: ignore[no-untyped-def]
    # Our parcel limit is raised to 40 kg, but Acme caps a piece at 70 lb
    # (about 31.75 kg), so a 32 kg crate passes our rules and the carrier rejects it.
    system = build_system(Settings(max_parcel_grams=40_000, parcel_specs={"CRATE-32": 32_000}))
    order_id = system.ordering.start_order("cust-1", delivery_address)
    system.ordering.add_line(order_id, "CRATE-32", 1, "120.00")
    system.ordering.place_order(order_id)
    system.pump()
    shipment = shipment_of(system, order_id)
    assert shipment.status == "requested"
    assert shipment.notes == ("booking rejected: E203 PIECE OVERWEIGHT",)


def test_poison_messages_are_dead_lettered(system: System, place_order: PlaceOrder) -> None:
    heavy = place_order(("ANVIL-50", 1, "999.00"))
    unknown = place_order(("NOT-IN-CATALOG", 1, "1.00"))
    fine = place_order()
    system.pump()

    reasons = [reason for _, reason in system.shipping_subscriber.inbox.dead_letters]
    assert len(reasons) == 2
    assert "over the 20.000 kg parcel limit" in reasons[0]
    assert "no parcel spec for SKU NOT-IN-CATALOG" in reasons[1]
    assert system.shipping.find_by_order(heavy) is None
    assert system.shipping.find_by_order(unknown) is None
    assert shipment_of(system, fine).status == "booked"  # the queue keeps moving


def test_consumer_failure_is_redelivered(system: System, place_order: PlaceOrder) -> None:
    failures = {"left": 1}
    real_schedule = system.shipping.schedule

    def flaky_schedule(command):  # type: ignore[no-untyped-def]
        if failures["left"]:
            failures["left"] -= 1
            raise RuntimeError("database briefly unavailable")
        return real_schedule(command)

    system.shipping.schedule = flaky_schedule  # type: ignore[method-assign]
    order_id = place_order()
    assert system.pump() == 0
    assert isinstance(system.ordering_relay.last_error, RuntimeError)
    assert len(system.ordering_outbox.pending) == 1

    assert system.pump() == 1
    assert shipment_of(system, order_id).status == "booked"


def test_scan_for_cancelled_shipment_is_rejected(system: System, place_order: PlaceOrder) -> None:
    order_id = place_order()
    system.pump()
    ref = shipment_of(system, order_id).tracking_number
    assert ref is not None
    system.ordering.cancel_order(order_id, "x")
    system.pump()
    with pytest.raises(DomainError, match="cancelled"):
        system.carrier_webhook({"ref": ref, "evt": "PU"})


def test_delivery_without_pickup_scan_still_ships_the_order(system: System, place_order: PlaceOrder) -> None:
    order_id = place_order()
    system.pump()
    ref = shipment_of(system, order_id).tracking_number
    assert ref is not None
    system.carrier_webhook(system.carrier_api.scan(ref, "DLV"))
    system.pump()
    order = system.ordering.get_order(order_id)
    assert (order.status, order.tracking_number) == ("delivered", ref)
