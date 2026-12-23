"""Ordering's model: what a customer bought, for how much, and where it goes.

In this context an "order" is a commercial agreement. It knows prices and
customers but nothing about parcels, weights or carriers; those words belong
to Shipping.
"""

from __future__ import annotations

import re
import uuid
from dataclasses import dataclass
from decimal import Decimal, InvalidOperation
from enum import Enum

from ddd_contexts.ordering.domain.events import (
    OrderCancelled,
    OrderDelivered,
    OrderLineAdded,
    OrderLineRemoved,
    OrderPlaced,
    OrderShipped,
    OrderStarted,
)
from ddd_contexts.shared_kernel.domain import AggregateRoot, DomainError

_CENTS = Decimal("0.01")


@dataclass(frozen=True)
class Money:
    """Exact, non-negative amount in one currency."""

    amount: Decimal
    currency: str

    def __post_init__(self) -> None:
        if not isinstance(self.amount, Decimal) or not self.amount.is_finite():
            raise DomainError(f"invalid amount {self.amount!r}")
        if not re.fullmatch(r"[A-Z]{3}", self.currency):
            raise DomainError(f"currency must be an ISO 4217 code, got {self.currency!r}")
        if self.amount < 0:
            raise DomainError("money cannot be negative")
        if self.amount != self.amount.quantize(_CENTS):
            raise DomainError(f"{self.amount} has more than two decimal places")

    @classmethod
    def of(cls, amount: str | int | Decimal, currency: str = "USD") -> Money:
        try:
            value = Decimal(str(amount))
        except InvalidOperation as exc:
            raise DomainError(f"invalid amount {amount!r}") from exc
        return cls(value, currency)

    @classmethod
    def zero(cls, currency: str) -> Money:
        return cls(Decimal("0.00"), currency)

    def __add__(self, other: Money) -> Money:
        if other.currency != self.currency:
            raise DomainError(f"cannot add {other.currency} to {self.currency}")
        return Money(self.amount + other.amount, self.currency)

    def times(self, quantity: int) -> Money:
        return Money(self.amount * quantity, self.currency)

    def __str__(self) -> str:
        return f"{self.amount:.2f} {self.currency}"


@dataclass(frozen=True)
class Sku:
    """Stock-keeping unit: the catalogue code for something we sell."""

    value: str

    def __post_init__(self) -> None:
        if not re.fullmatch(r"[A-Z0-9][A-Z0-9-]{2,19}", self.value):
            raise DomainError(f"invalid SKU {self.value!r}")


@dataclass(frozen=True)
class DeliveryAddress:
    """Where the customer asked us to send the order, as they typed it."""

    recipient: str
    street: str
    city: str
    postal_code: str
    country: str

    def __post_init__(self) -> None:
        for name in ("recipient", "street", "city", "postal_code"):
            if not getattr(self, name).strip():
                raise DomainError(f"delivery address {name} is required")
        if not re.fullmatch(r"[A-Z]{2}", self.country):
            raise DomainError(f"country must be an ISO 3166 alpha-2 code, got {self.country!r}")


@dataclass(frozen=True)
class OrderLine:
    sku: Sku
    quantity: int
    unit_price: Money

    @property
    def subtotal(self) -> Money:
        return self.unit_price.times(self.quantity)


class OrderStatus(Enum):
    DRAFT = "draft"
    PLACED = "placed"
    SHIPPED = "shipped"
    DELIVERED = "delivered"
    CANCELLED = "cancelled"


class Order(AggregateRoot):
    """Aggregate root guarding the order's invariants.

    Invariants:
    * lines can only change while the order is a draft;
    * an order needs at least one line to be placed;
    * every price is in the order's currency, and one SKU has one price;
    * shipped or delivered orders cannot be cancelled.
    """

    MAX_LINES = 50
    MAX_QUANTITY_PER_LINE = 99

    def __init__(self, order_id: str, customer_id: str, ship_to: DeliveryAddress, currency: str) -> None:
        super().__init__(order_id)
        self.customer_id = customer_id
        self.ship_to = ship_to
        self.currency = currency
        self.status = OrderStatus.DRAFT
        self.tracking_number: str | None = None
        self.cancellation_reason: str | None = None
        self._lines: dict[Sku, OrderLine] = {}

    @classmethod
    def start(
        cls,
        customer_id: str,
        ship_to: DeliveryAddress,
        currency: str = "USD",
        order_id: str | None = None,
    ) -> Order:
        if not customer_id.strip():
            raise DomainError("customer id is required")
        Money.zero(currency)  # validates the currency code
        order = cls(order_id or f"ord-{uuid.uuid4().hex[:12]}", customer_id, ship_to, currency)
        order._record(OrderStarted(order_id=order.id, customer_id=customer_id))
        return order

    @property
    def lines(self) -> tuple[OrderLine, ...]:
        return tuple(self._lines.values())

    @property
    def total(self) -> Money:
        total = Money.zero(self.currency)
        for line in self._lines.values():
            total = total + line.subtotal
        return total

    def add_line(self, sku: Sku, quantity: int, unit_price: Money) -> None:
        self._require(OrderStatus.DRAFT, "add lines")
        if quantity <= 0:
            raise DomainError("quantity must be positive")
        if unit_price.currency != self.currency:
            raise DomainError(f"price is in {unit_price.currency}, order is in {self.currency}")

        existing = self._lines.get(sku)
        if existing is not None:
            if existing.unit_price != unit_price:
                raise DomainError(f"{sku.value} is already on the order at {existing.unit_price}")
            new_quantity = existing.quantity + quantity
        else:
            if len(self._lines) >= self.MAX_LINES:
                raise DomainError(f"an order holds at most {self.MAX_LINES} lines")
            new_quantity = quantity
        if new_quantity > self.MAX_QUANTITY_PER_LINE:
            raise DomainError(f"at most {self.MAX_QUANTITY_PER_LINE} units of {sku.value} per order")

        self._lines[sku] = OrderLine(sku, new_quantity, unit_price)
        self._record(OrderLineAdded(order_id=self.id, sku=sku.value, quantity=quantity))

    def remove_line(self, sku: Sku) -> None:
        self._require(OrderStatus.DRAFT, "remove lines")
        if sku not in self._lines:
            raise DomainError(f"{sku.value} is not on the order")
        del self._lines[sku]
        self._record(OrderLineRemoved(order_id=self.id, sku=sku.value))

    def place(self) -> None:
        self._require(OrderStatus.DRAFT, "place the order")
        if not self._lines:
            raise DomainError("cannot place an empty order")
        self.status = OrderStatus.PLACED
        self._record(
            OrderPlaced(
                order_id=self.id,
                customer_id=self.customer_id,
                ship_to=self.ship_to,
                lines=self.lines,
                total=self.total,
            )
        )

    def cancel(self, reason: str) -> None:
        if not reason.strip():
            raise DomainError("a cancellation reason is required")
        if self.status in (OrderStatus.SHIPPED, OrderStatus.DELIVERED):
            raise DomainError(f"order {self.id} has already shipped")
        if self.status is OrderStatus.CANCELLED:
            raise DomainError(f"order {self.id} is already cancelled")
        was_placed = self.status is OrderStatus.PLACED
        self.status = OrderStatus.CANCELLED
        self.cancellation_reason = reason
        self._record(OrderCancelled(order_id=self.id, reason=reason, was_placed=was_placed))

    def mark_shipped(self, tracking_number: str) -> None:
        self._require(OrderStatus.PLACED, "mark the order shipped")
        if not tracking_number.strip():
            raise DomainError("tracking number is required")
        self.status = OrderStatus.SHIPPED
        self.tracking_number = tracking_number
        self._record(OrderShipped(order_id=self.id, tracking_number=tracking_number))

    def mark_delivered(self) -> None:
        self._require(OrderStatus.SHIPPED, "mark the order delivered")
        self.status = OrderStatus.DELIVERED
        self._record(OrderDelivered(order_id=self.id))

    def _require(self, status: OrderStatus, action: str) -> None:
        if self.status is not status:
            raise DomainError(f"cannot {action}: order {self.id} is {self.status.value}")
