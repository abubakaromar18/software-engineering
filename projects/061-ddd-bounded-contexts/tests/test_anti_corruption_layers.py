"""The ACLs are pure translators, so they are tested with hand-built messages."""

from __future__ import annotations

import copy
from decimal import Decimal
from typing import Any

import pytest

from ddd_contexts.external.acme_freight import FakeAcmeFreightApi
from ddd_contexts.ordering.acl import shipping_translator
from ddd_contexts.platform.messaging import Message, TranslationError
from ddd_contexts.shipping.acl.carrier_adapter import AcmeFreightAdapter, consignee_field, pounds
from ddd_contexts.shipping.acl.ordering_translator import OrderingTranslator
from ddd_contexts.shipping.application.ports import (
    CancelShipment,
    CarrierRejected,
    CarrierUnavailable,
    ScheduleShipment,
    TrackingStatus,
)
from ddd_contexts.shipping.domain.model import Address, Parcel, Weight
from ddd_contexts.shipping.infrastructure.catalog import InMemoryParcelSpecCatalog

PLACED: dict[str, Any] = {
    "order_id": "ord-1",
    "customer_id": "cust-1",
    "placed_at": "2026-12-23T10:00:00+00:00",
    "ship_to": {
        "recipient": "Ada Lovelace",
        "street": "12 Analytical Way\nFlat 3",
        "city": "London",
        "postal_code": "nw1 6xe",
        "country": "gb",
    },
    "lines": [{"sku": "MUG-001", "quantity": 2}],
    "total": {"amount": "16.00", "currency": "USD"},
}


def message(message_type: str, payload: dict[str, Any]) -> Message:
    return Message("m-1", message_type, "2026-12-23T10:00:00+00:00", payload)


@pytest.fixture
def translator() -> OrderingTranslator:
    return OrderingTranslator(InMemoryParcelSpecCatalog({"MUG-001": 450}))


class TestOrderingToShipping:
    def test_order_placed_becomes_schedule_command(self, translator: OrderingTranslator) -> None:
        command = translator.translate(message("ordering.order_placed.v1", PLACED))
        assert isinstance(command, ScheduleShipment)
        assert command.order_ref == "ord-1"
        expected = Address("Ada Lovelace", ("12 Analytical Way", "Flat 3"), "London", "NW1 6XE", "GB")
        assert command.destination == expected
        (item,) = command.items
        assert (item.sku, item.unit_weight, item.quantity) == ("MUG-001", Weight(450), 2)

    def test_prices_and_customers_do_not_cross_the_boundary(self, translator: OrderingTranslator) -> None:
        command = translator.translate(message("ordering.order_placed.v1", PLACED))
        assert "total" not in vars(command) and "customer_id" not in vars(command)

    def test_order_cancelled(self, translator: OrderingTranslator) -> None:
        command = translator.translate(message("ordering.order_cancelled.v1", {"order_id": "ord-1", "reason": "x"}))
        assert command == CancelShipment(order_ref="ord-1", reason="x")

    @pytest.mark.parametrize(
        ("mutate", "error"),
        [
            (lambda p: p.pop("order_id"), "missing field 'order_id'"),
            (lambda p: p["lines"].clear(), "no lines"),
            (lambda p: p["lines"][0].update(quantity="2"), "must be int"),
            (lambda p: p["lines"][0].update(quantity=True), "must be int"),
            (lambda p: p["lines"][0].update(quantity=0), "quantity must be positive"),
            (lambda p: p["lines"][0].update(sku="UNKNOWN"), "no parcel spec"),
            (lambda p: p["ship_to"].update(street=" , "), "unusable delivery address"),
        ],
    )
    def test_bad_messages_raise_translation_error(
        self, translator: OrderingTranslator, mutate: Any, error: str
    ) -> None:
        payload = copy.deepcopy(PLACED)
        mutate(payload)
        with pytest.raises(TranslationError, match=error):
            translator.translate(message("ordering.order_placed.v1", payload))

    def test_unknown_version_is_rejected(self, translator: OrderingTranslator) -> None:
        with pytest.raises(TranslationError, match="does not understand"):
            translator.translate(message("ordering.order_placed.v2", PLACED))


class TestShippingToOrdering:
    def test_dispatched(self) -> None:
        command = shipping_translator.translate(
            message("shipping.shipment_dispatched.v1", {"order_ref": "ord-1", "tracking_number": "AF1"})
        )
        assert command == shipping_translator.MarkOrderShipped("ord-1", "AF1")

    def test_delivered(self) -> None:
        command = shipping_translator.translate(message("shipping.shipment_delivered.v1", {"order_ref": "ord-1"}))
        assert command == shipping_translator.MarkOrderDelivered("ord-1")

    def test_missing_tracking_number(self) -> None:
        with pytest.raises(TranslationError, match="tracking_number"):
            shipping_translator.translate(message("shipping.shipment_dispatched.v1", {"order_ref": "ord-1"}))


class TestCarrierAdapter:
    destination = Address("Ada | Co", ("12 Analytical Way", "Flat 3", "Floor 2"), "London", "NW1 6XE", "GB")

    def test_pounds_round_up(self) -> None:
        assert pounds(Weight(453)) == Decimal("1.00")
        assert pounds(Weight(1_000)) == Decimal("2.21")

    def test_consignee_format(self) -> None:
        assert consignee_field(self.destination) == "Ada / Co|12 Analytical Way|Flat 3, Floor 2|London|NW1 6XE|GB"

    def test_long_fields_are_truncated(self) -> None:
        long = Address("N" * 50, ("L",), "C", "P", "GB")
        assert consignee_field(long).split("|")[0] == "N" * 35

    def test_book_and_cancel(self) -> None:
        api = FakeAcmeFreightApi()
        adapter = AcmeFreightAdapter(api)
        ref = adapter.book(self.destination, [Parcel((("MUG", 2),), Weight(900))])
        assert api.consignments[ref].pieces == [{"wt_lb": "1.99", "qty": 2}]
        adapter.cancel(ref)
        assert api.consignments[ref].state == "VOID"

    def test_outage_is_temporary(self) -> None:
        api = FakeAcmeFreightApi()
        api.online = False
        with pytest.raises(CarrierUnavailable):
            AcmeFreightAdapter(api).book(self.destination, [Parcel((("MUG", 1),), Weight(450))])

    def test_error_codes_become_rejections(self) -> None:
        api = FakeAcmeFreightApi()
        adapter = AcmeFreightAdapter(api)
        with pytest.raises(CarrierRejected, match="E203"):
            adapter.book(self.destination, [Parcel((("ANVIL", 1),), Weight(40_000))])
        with pytest.raises(CarrierRejected, match="E404"):
            adapter.cancel("AF-NOPE")

    @pytest.mark.parametrize(
        ("code", "status"),
        [("PU", TrackingStatus.DISPATCHED), ("DLV", TrackingStatus.DELIVERED), ("EXC", TrackingStatus.EXCEPTION)],
    )
    def test_webhook_codes(self, code: str, status: TrackingStatus) -> None:
        update = AcmeFreightAdapter.translate_webhook({"ref": "AF1", "evt": code, "rmk": "note"})
        assert update is not None
        assert (update.tracking_number, update.status, update.note) == ("AF1", status, "note")

    def test_informational_scans_are_ignored(self) -> None:
        assert AcmeFreightAdapter.translate_webhook({"ref": "AF1", "evt": "INF"}) is None

    def test_unknown_scan_code(self) -> None:
        with pytest.raises(TranslationError, match="unknown Acme scan code"):
            AcmeFreightAdapter.translate_webhook({"ref": "AF1", "evt": "ZZZ"})
