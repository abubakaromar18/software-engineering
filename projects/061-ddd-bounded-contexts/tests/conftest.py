from __future__ import annotations

import pytest

from ddd_contexts.bootstrap import System, build_system
from ddd_contexts.ordering.domain.model import DeliveryAddress
from ddd_contexts.shipping.domain.model import Address


@pytest.fixture
def delivery_address() -> DeliveryAddress:
    return DeliveryAddress("Ada Lovelace", "12 Analytical Way, Flat 3", "London", "NW1 6XE", "GB")


@pytest.fixture
def shipping_address() -> Address:
    return Address("Ada Lovelace", ("12 Analytical Way",), "London", "NW1 6XE", "GB")


@pytest.fixture
def system() -> System:
    return build_system()


@pytest.fixture
def place_order(system: System, delivery_address: DeliveryAddress):  # type: ignore[no-untyped-def]
    """Place an order with the given (sku, quantity, price) lines and return its id."""

    def _place(*lines: tuple[str, int, str]) -> str:
        order_id = system.ordering.start_order("cust-ada", delivery_address)
        for sku, quantity, price in lines or (("MUG-001", 2, "8.00"),):
            system.ordering.add_line(order_id, sku, quantity, price)
        system.ordering.place_order(order_id)
        return order_id

    return _place
