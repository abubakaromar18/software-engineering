"""Ordering's application service: one method per use case.

Each method opens a unit of work, asks the aggregate to do the work and
commits. Business rules live in the aggregate, not here.
"""

from __future__ import annotations

from collections.abc import Callable
from dataclasses import dataclass

from ddd_contexts.ordering.domain.model import DeliveryAddress, Money, Order, Sku
from ddd_contexts.platform.persistence import UnitOfWork

OrderUnitOfWork = Callable[[], UnitOfWork[Order]]


@dataclass(frozen=True)
class OrderLineView:
    sku: str
    quantity: int
    unit_price: str
    subtotal: str


@dataclass(frozen=True)
class OrderView:
    """Read-only snapshot handed to callers, so the aggregate never escapes."""

    order_id: str
    customer_id: str
    status: str
    total: str
    lines: tuple[OrderLineView, ...]
    tracking_number: str | None


class OrderingService:
    def __init__(self, unit_of_work: OrderUnitOfWork) -> None:
        self._uow = unit_of_work

    def start_order(self, customer_id: str, ship_to: DeliveryAddress, currency: str = "USD") -> str:
        with self._uow() as uow:
            order = Order.start(customer_id, ship_to, currency)
            uow.add(order)
            uow.commit()
            return order.id

    def add_line(self, order_id: str, sku: str, quantity: int, unit_price: str) -> None:
        with self._uow() as uow:
            order = uow.get(order_id)
            order.add_line(Sku(sku), quantity, Money.of(unit_price, order.currency))
            uow.commit()

    def remove_line(self, order_id: str, sku: str) -> None:
        with self._uow() as uow:
            uow.get(order_id).remove_line(Sku(sku))
            uow.commit()

    def place_order(self, order_id: str) -> None:
        with self._uow() as uow:
            uow.get(order_id).place()
            uow.commit()

    def cancel_order(self, order_id: str, reason: str) -> None:
        with self._uow() as uow:
            uow.get(order_id).cancel(reason)
            uow.commit()

    def mark_shipped(self, order_id: str, tracking_number: str) -> None:
        with self._uow() as uow:
            uow.get(order_id).mark_shipped(tracking_number)
            uow.commit()

    def mark_delivered(self, order_id: str) -> None:
        with self._uow() as uow:
            uow.get(order_id).mark_delivered()
            uow.commit()

    def get_order(self, order_id: str) -> OrderView:
        with self._uow() as uow:
            order = uow.get(order_id)
            return OrderView(
                order_id=order.id,
                customer_id=order.customer_id,
                status=order.status.value,
                total=str(order.total),
                lines=tuple(
                    OrderLineView(line.sku.value, line.quantity, str(line.unit_price), str(line.subtotal))
                    for line in order.lines
                ),
                tracking_number=order.tracking_number,
            )
