"""Composition root: the only module that knows both contexts exist.

It builds each context's persistence, outbox and services, then connects
them through the message bus. Neither context imports the other; this file
is where they meet, and it only passes messages between them.
"""

from __future__ import annotations

from collections.abc import Mapping
from dataclasses import dataclass, field
from typing import Any

from ddd_contexts.external.acme_freight import FakeAcmeFreightApi
from ddd_contexts.ordering import contracts as ordering_contracts
from ddd_contexts.ordering.application.service import OrderingService
from ddd_contexts.ordering.application.subscriber import ShippingEventsSubscriber
from ddd_contexts.ordering.domain.model import Order
from ddd_contexts.platform.messaging import InMemoryMessageBus
from ddd_contexts.platform.outbox import Outbox, OutboxRelay
from ddd_contexts.platform.persistence import InMemoryAggregateStore, InMemoryUnitOfWork
from ddd_contexts.shipping import contracts as shipping_contracts
from ddd_contexts.shipping.acl.carrier_adapter import AcmeFreightAdapter
from ddd_contexts.shipping.acl.ordering_translator import OrderingTranslator
from ddd_contexts.shipping.application.service import ShippingService
from ddd_contexts.shipping.application.subscriber import OrderingEventsSubscriber
from ddd_contexts.shipping.domain.model import Shipment, Weight
from ddd_contexts.shipping.infrastructure.catalog import InMemoryParcelSpecCatalog

DEMO_PARCEL_SPECS: Mapping[str, int] = {
    "MUG-001": 450,
    "TEE-002": 220,
    "KETTLE-03": 1_800,
    "DUMBBELL-10": 10_000,
    "ANVIL-50": 50_000,
}


@dataclass(frozen=True)
class Settings:
    max_parcel_grams: int = 20_000
    parcel_specs: Mapping[str, int] = field(default_factory=lambda: dict(DEMO_PARCEL_SPECS))


@dataclass
class System:
    ordering: OrderingService
    shipping: ShippingService
    bus: InMemoryMessageBus
    ordering_outbox: Outbox
    shipping_outbox: Outbox
    ordering_relay: OutboxRelay
    shipping_relay: OutboxRelay
    ordering_subscriber: ShippingEventsSubscriber
    shipping_subscriber: OrderingEventsSubscriber
    carrier_api: FakeAcmeFreightApi

    def pump(self, max_rounds: int = 20) -> int:
        """Relay outbox messages until both contexts are quiet."""
        total = 0
        for _ in range(max_rounds):
            sent = self.ordering_relay.flush() + self.shipping_relay.flush()
            if sent == 0:
                return total
            total += sent
        raise RuntimeError(f"message pump did not settle after {max_rounds} rounds")

    def carrier_webhook(self, payload: Mapping[str, Any]) -> None:
        """Entry point for the carrier's HTTP callback."""
        update = AcmeFreightAdapter.translate_webhook(payload)
        if update is not None:
            self.shipping.apply_carrier_update(update)


def build_system(settings: Settings | None = None, carrier_api: FakeAcmeFreightApi | None = None) -> System:
    settings = settings or Settings()
    carrier_api = carrier_api or FakeAcmeFreightApi()
    bus = InMemoryMessageBus()

    # Ordering: its own store and outbox, nothing shared with Shipping.
    order_store: InMemoryAggregateStore[Order] = InMemoryAggregateStore()
    ordering_outbox = Outbox()
    ordering = OrderingService(
        lambda: InMemoryUnitOfWork(order_store, ordering_outbox, ordering_contracts.to_integration_message)
    )

    # Shipping.
    shipment_store: InMemoryAggregateStore[Shipment] = InMemoryAggregateStore()
    shipping_outbox = Outbox()
    shipping = ShippingService(
        lambda: InMemoryUnitOfWork(shipment_store, shipping_outbox, shipping_contracts.to_integration_message),
        carrier=AcmeFreightAdapter(carrier_api),
        max_parcel_weight=Weight(settings.max_parcel_grams),
    )

    # Wiring: each subscriber listens for the message types its ACL understands.
    ordering_subscriber = ShippingEventsSubscriber(ordering)
    shipping_subscriber = OrderingEventsSubscriber(
        shipping, OrderingTranslator(InMemoryParcelSpecCatalog(settings.parcel_specs))
    )
    for message_type in ordering_subscriber.message_types:
        bus.subscribe(message_type, ordering_subscriber)
    for message_type in shipping_subscriber.message_types:
        bus.subscribe(message_type, shipping_subscriber)

    return System(
        ordering=ordering,
        shipping=shipping,
        bus=bus,
        ordering_outbox=ordering_outbox,
        shipping_outbox=shipping_outbox,
        ordering_relay=OutboxRelay(ordering_outbox, bus),
        shipping_relay=OutboxRelay(shipping_outbox, bus),
        ordering_subscriber=ordering_subscriber,
        shipping_subscriber=shipping_subscriber,
        carrier_api=carrier_api,
    )
