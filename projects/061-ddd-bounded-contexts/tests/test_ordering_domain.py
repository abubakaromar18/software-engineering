from __future__ import annotations

from decimal import Decimal

import pytest

from ddd_contexts.ordering import contracts
from ddd_contexts.ordering.domain.events import OrderCancelled, OrderPlaced, OrderStarted
from ddd_contexts.ordering.domain.model import DeliveryAddress, Money, Order, OrderStatus, Sku
from ddd_contexts.shared_kernel.domain import DomainError

MUG = Sku("MUG-001")
TEE = Sku("TEE-002")


def new_order(address: DeliveryAddress) -> Order:
    order = Order.start("cust-1", address, order_id="ord-1")
    order.pull_events()
    return order


class TestMoney:
    def test_exact_arithmetic(self) -> None:
        assert Money.of("0.10") + Money.of("0.20") == Money.of("0.30")
        assert Money.of("19.99").times(3) == Money.of("59.97")

    def test_rejects_mixed_currency(self) -> None:
        with pytest.raises(DomainError, match="cannot add"):
            _ = Money.of("1.00", "USD") + Money.of("1.00", "EUR")

    @pytest.mark.parametrize("amount", ["-1", "1.234", "abc", "NaN"])
    def test_rejects_invalid_amounts(self, amount: str) -> None:
        with pytest.raises(DomainError):
            Money.of(amount)

    def test_rejects_bad_currency(self) -> None:
        with pytest.raises(DomainError, match="ISO 4217"):
            Money(Decimal("1.00"), "usd")


class TestValueObjects:
    @pytest.mark.parametrize("value", ["", "ab", "mug-001", "X" * 21])
    def test_invalid_sku(self, value: str) -> None:
        with pytest.raises(DomainError):
            Sku(value)

    def test_address_requires_fields(self) -> None:
        with pytest.raises(DomainError, match="city"):
            DeliveryAddress("Ada", "1 Way", " ", "N1", "GB")
        with pytest.raises(DomainError, match="country"):
            DeliveryAddress("Ada", "1 Way", "London", "N1", "GBR")


class TestOrderLifecycle:
    def test_start_records_event(self, delivery_address: DeliveryAddress) -> None:
        order = Order.start("cust-1", delivery_address)
        assert order.status is OrderStatus.DRAFT
        assert [type(e) for e in order.pull_events()] == [OrderStarted]

    def test_lines_merge_and_total(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        order.add_line(MUG, 2, Money.of("8.00"))
        order.add_line(MUG, 1, Money.of("8.00"))
        order.add_line(TEE, 1, Money.of("15.50"))
        assert [(line.sku.value, line.quantity) for line in order.lines] == [("MUG-001", 3), ("TEE-002", 1)]
        assert order.total == Money.of("39.50")

    def test_same_sku_cannot_have_two_prices(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        order.add_line(MUG, 1, Money.of("8.00"))
        with pytest.raises(DomainError, match="already on the order"):
            order.add_line(MUG, 1, Money.of("9.00"))

    def test_quantity_limits(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        with pytest.raises(DomainError, match="positive"):
            order.add_line(MUG, 0, Money.of("8.00"))
        order.add_line(MUG, Order.MAX_QUANTITY_PER_LINE, Money.of("8.00"))
        with pytest.raises(DomainError, match="at most"):
            order.add_line(MUG, 1, Money.of("8.00"))

    def test_line_count_limit(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        for i in range(Order.MAX_LINES):
            order.add_line(Sku(f"SKU-{i:03d}"), 1, Money.of("1.00"))
        with pytest.raises(DomainError, match="lines"):
            order.add_line(Sku("SKU-OVER"), 1, Money.of("1.00"))

    def test_currency_must_match(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        with pytest.raises(DomainError, match="EUR"):
            order.add_line(MUG, 1, Money.of("8.00", "EUR"))

    def test_cannot_place_empty_order(self, delivery_address: DeliveryAddress) -> None:
        with pytest.raises(DomainError, match="empty"):
            new_order(delivery_address).place()

    def test_place_freezes_lines(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        order.add_line(MUG, 2, Money.of("8.00"))
        order.remove_line(MUG)
        order.add_line(TEE, 1, Money.of("15.00"))
        order.place()
        events = order.pull_events()
        placed = events[-1]
        assert isinstance(placed, OrderPlaced)
        assert placed.total == Money.of("15.00")
        with pytest.raises(DomainError, match="is placed"):
            order.add_line(MUG, 1, Money.of("8.00"))
        with pytest.raises(DomainError, match="is placed"):
            order.remove_line(TEE)

    def test_ship_then_deliver(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        order.add_line(MUG, 1, Money.of("8.00"))
        with pytest.raises(DomainError):
            order.mark_shipped("AF1")
        order.place()
        order.mark_shipped("AF1")
        assert order.tracking_number == "AF1"
        order.mark_delivered()
        assert order.status is OrderStatus.DELIVERED

    def test_cancel_rules(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        order.add_line(MUG, 1, Money.of("8.00"))
        order.place()
        with pytest.raises(DomainError, match="reason"):
            order.cancel(" ")
        order.cancel("customer request")
        cancelled = order.pull_events()[-1]
        assert isinstance(cancelled, OrderCancelled) and cancelled.was_placed
        with pytest.raises(DomainError, match="already cancelled"):
            order.cancel("again")

    def test_cannot_cancel_after_shipping(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        order.add_line(MUG, 1, Money.of("8.00"))
        order.place()
        order.mark_shipped("AF1")
        with pytest.raises(DomainError, match="already shipped"):
            order.cancel("too late")


class TestPublishedLanguage:
    def test_order_placed_contract(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        order.add_line(MUG, 2, Money.of("8.00"))
        order.place()
        (event,) = order.pull_events()[-1:]
        message = contracts.to_integration_message(event)
        assert message is not None
        assert message.type == "ordering.order_placed.v1"
        assert message.message_id == event.event_id
        assert message.payload["lines"] == [{"sku": "MUG-001", "quantity": 2}]
        assert message.payload["total"] == {"amount": "16.00", "currency": "USD"}
        assert message.payload["ship_to"]["postal_code"] == "NW1 6XE"

    def test_internal_events_stay_private(self, delivery_address: DeliveryAddress) -> None:
        order = Order.start("cust-1", delivery_address)
        order.add_line(MUG, 1, Money.of("8.00"))
        assert all(contracts.to_integration_message(e) is None for e in order.pull_events())

    def test_draft_cancellation_is_not_published(self, delivery_address: DeliveryAddress) -> None:
        order = new_order(delivery_address)
        order.cancel("never mind")
        (event,) = order.pull_events()
        assert contracts.to_integration_message(event) is None
