from __future__ import annotations

import pytest

from ddd_contexts.shared_kernel.domain import DomainError
from ddd_contexts.shipping import contracts
from ddd_contexts.shipping.domain.events import ShipmentDelivered, ShipmentDispatched
from ddd_contexts.shipping.domain.model import Address, Item, Shipment, ShipmentStatus, Weight, pack

LIMIT = Weight(20_000)


def shipment(address: Address, *items: Item) -> Shipment:
    s = Shipment.request("ord-1", address, items or (Item("MUG-001", Weight(450), 2),), LIMIT, shipment_id="shp-1")
    s.pull_events()
    return s


class TestPacking:
    def test_single_parcel_when_it_fits(self) -> None:
        (parcel,) = pack([Item("MUG", Weight(450), 4), Item("TEE", Weight(220), 2)], LIMIT)
        assert parcel.weight == Weight(2_240)
        assert parcel.contents == (("MUG", 4), ("TEE", 2))

    def test_first_fit_decreasing_splits_heavy_orders(self) -> None:
        parcels = pack([Item("DB10", Weight(10_000), 3), Item("KETTLE", Weight(1_800), 2)], LIMIT)
        assert [p.weight.grams for p in parcels] == [20_000, 13_600]
        assert all(p.weight <= LIMIT for p in parcels)

    def test_no_unit_is_lost(self) -> None:
        items = [Item("A", Weight(7_000), 5), Item("B", Weight(3_000), 7), Item("C", Weight(500), 11)]
        parcels = pack(items, LIMIT)
        packed = sum(n for p in parcels for _, n in p.contents)
        assert packed == 23
        assert sum(p.weight.grams for p in parcels) == 5 * 7_000 + 7 * 3_000 + 11 * 500

    def test_oversized_unit_is_rejected(self) -> None:
        with pytest.raises(DomainError, match=r"over the 20\.000 kg parcel limit"):
            pack([Item("ANVIL", Weight(50_000), 1)], LIMIT)

    def test_nothing_to_ship(self) -> None:
        with pytest.raises(DomainError):
            pack([], LIMIT)


class TestValueObjects:
    def test_weight_validation(self) -> None:
        with pytest.raises(DomainError):
            Weight(-1)
        assert str(Weight(1_250)) == "1.250 kg"

    def test_address_lines(self) -> None:
        with pytest.raises(DomainError, match="one to three"):
            Address("Ada", (), "London", "N1", "GB")
        with pytest.raises(DomainError, match="one to three"):
            Address("Ada", ("a", "b", "c", "d"), "London", "N1", "GB")

    def test_item_validation(self) -> None:
        with pytest.raises(DomainError):
            Item("X", Weight(0), 1)
        with pytest.raises(DomainError):
            Item("X", Weight(1), 0)


class TestShipmentLifecycle:
    def test_happy_path(self, shipping_address: Address) -> None:
        s = shipment(shipping_address)
        s.book("acme", "AF1")
        s.dispatch()
        s.deliver()
        assert s.status is ShipmentStatus.DELIVERED
        assert [type(e) for e in s.pull_events()][-2:] == [ShipmentDispatched, ShipmentDelivered]

    def test_cannot_dispatch_before_booking(self, shipping_address: Address) -> None:
        with pytest.raises(DomainError, match="requested"):
            shipment(shipping_address).dispatch()

    def test_delivery_scan_implies_dispatch(self, shipping_address: Address) -> None:
        s = shipment(shipping_address)
        s.book("acme", "AF1")
        s.pull_events()
        s.deliver()
        assert [type(e) for e in s.pull_events()] == [ShipmentDispatched, ShipmentDelivered]

    def test_cancel_only_before_dispatch(self, shipping_address: Address) -> None:
        s = shipment(shipping_address)
        s.book("acme", "AF1")
        assert s.can_be_cancelled
        s.dispatch()
        assert not s.can_be_cancelled
        with pytest.raises(DomainError, match="no longer be cancelled"):
            s.cancel("late")

    def test_has_reached(self, shipping_address: Address) -> None:
        s = shipment(shipping_address)
        s.book("acme", "AF1")
        assert s.has_reached(ShipmentStatus.REQUESTED)
        assert s.has_reached(ShipmentStatus.BOOKED)
        assert not s.has_reached(ShipmentStatus.DISPATCHED)
        s.cancel("x")
        assert s.has_reached(ShipmentStatus.CANCELLED)
        assert not s.has_reached(ShipmentStatus.REQUESTED)

    def test_problems_are_noted_until_closed(self, shipping_address: Address) -> None:
        s = shipment(shipping_address)
        s.note_problem("address unclear")
        assert s.notes == ["address unclear"]
        s.cancel("x")
        with pytest.raises(DomainError, match="closed"):
            s.note_problem("again")

    def test_published_events(self, shipping_address: Address) -> None:
        s = shipment(shipping_address)
        s.book("acme", "AF1")
        booked = s.pull_events()
        assert contracts.to_integration_message(booked[0]) is None
        s.dispatch()
        message = contracts.to_integration_message(s.pull_events()[0])
        assert message is not None
        assert message.type == "shipping.shipment_dispatched.v1"
        assert message.payload == {
            "shipment_id": "shp-1",
            "order_ref": "ord-1",
            "carrier": "acme",
            "tracking_number": "AF1",
        }
