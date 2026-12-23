"""Domain events of the Ordering context.

These are internal: they may reference Ordering's value objects and can change
freely. Only the ones mapped in ``ordering.contracts`` leave the context.
"""

from __future__ import annotations

from dataclasses import dataclass
from typing import TYPE_CHECKING

from ddd_contexts.shared_kernel.domain import DomainEvent

if TYPE_CHECKING:
    from ddd_contexts.ordering.domain.model import DeliveryAddress, Money, OrderLine


@dataclass(frozen=True)
class OrderStarted(DomainEvent):
    order_id: str
    customer_id: str


@dataclass(frozen=True)
class OrderLineAdded(DomainEvent):
    order_id: str
    sku: str
    quantity: int


@dataclass(frozen=True)
class OrderLineRemoved(DomainEvent):
    order_id: str
    sku: str


@dataclass(frozen=True)
class OrderPlaced(DomainEvent):
    order_id: str
    customer_id: str
    ship_to: DeliveryAddress
    lines: tuple[OrderLine, ...]
    total: Money


@dataclass(frozen=True)
class OrderCancelled(DomainEvent):
    order_id: str
    reason: str
    was_placed: bool


@dataclass(frozen=True)
class OrderShipped(DomainEvent):
    order_id: str
    tracking_number: str


@dataclass(frozen=True)
class OrderDelivered(DomainEvent):
    order_id: str
