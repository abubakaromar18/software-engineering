from __future__ import annotations

import pytest

from ddd_contexts.ordering import contracts
from ddd_contexts.ordering.domain.model import DeliveryAddress, Money, Order, OrderStatus, Sku
from ddd_contexts.platform.messaging import InMemoryMessageBus, Message
from ddd_contexts.platform.outbox import Inbox, Outbox, OutboxRelay
from ddd_contexts.platform.persistence import (
    AggregateNotFound,
    ConcurrencyConflict,
    InMemoryAggregateStore,
    InMemoryUnitOfWork,
)


def msg(n: int) -> Message:
    return Message(f"m-{n}", "test.thing.v1", "2026-12-23T00:00:00+00:00", {"n": n})


@pytest.fixture
def store() -> InMemoryAggregateStore[Order]:
    return InMemoryAggregateStore()


@pytest.fixture
def outbox() -> Outbox:
    return Outbox()


def uow(store: InMemoryAggregateStore[Order], outbox: Outbox) -> InMemoryUnitOfWork[Order]:
    return InMemoryUnitOfWork(store, outbox, contracts.to_integration_message)


def saved_draft(store: InMemoryAggregateStore[Order], outbox: Outbox, address: DeliveryAddress) -> str:
    with uow(store, outbox) as tx:
        order = Order.start("cust-1", address, order_id="ord-1")
        order.add_line(Sku("MUG-001"), 1, Money.of("8.00"))
        tx.add(order)
        tx.commit()
    return order.id


class TestUnitOfWork:
    def test_commit_persists_and_bumps_version(self, store, outbox, delivery_address) -> None:  # type: ignore[no-untyped-def]
        order_id = saved_draft(store, outbox, delivery_address)
        loaded = store.load(order_id)
        assert loaded is not None and loaded.version == 1

    def test_no_commit_means_rollback(self, store, outbox, delivery_address) -> None:  # type: ignore[no-untyped-def]
        order_id = saved_draft(store, outbox, delivery_address)
        with uow(store, outbox) as tx:
            tx.get(order_id).place()
        loaded = store.load(order_id)
        assert loaded is not None and loaded.status is OrderStatus.DRAFT
        assert outbox.pending == ()

    def test_outbox_written_with_state(self, store, outbox, delivery_address) -> None:  # type: ignore[no-untyped-def]
        order_id = saved_draft(store, outbox, delivery_address)
        assert outbox.pending == ()  # drafts are private
        with uow(store, outbox) as tx:
            tx.get(order_id).place()
            tx.commit()
        assert [m.type for m in outbox.pending] == ["ordering.order_placed.v1"]

    def test_loaded_copies_are_isolated(self, store, outbox, delivery_address) -> None:  # type: ignore[no-untyped-def]
        order_id = saved_draft(store, outbox, delivery_address)
        copy = store.load(order_id)
        assert copy is not None
        copy.place()
        reloaded = store.load(order_id)
        assert reloaded is not None and reloaded.status is OrderStatus.DRAFT

    def test_optimistic_concurrency(self, store, outbox, delivery_address) -> None:  # type: ignore[no-untyped-def]
        order_id = saved_draft(store, outbox, delivery_address)
        first, second = uow(store, outbox), uow(store, outbox)
        with first, second:
            first.get(order_id).place()
            second.get(order_id).cancel("changed mind")
            first.commit()
            with pytest.raises(ConcurrencyConflict, match="expected version 1, found 2"):
                second.commit()
        loaded = store.load(order_id)
        assert loaded is not None and loaded.status is OrderStatus.PLACED

    def test_missing_and_duplicate(self, store, outbox, delivery_address) -> None:  # type: ignore[no-untyped-def]
        order_id = saved_draft(store, outbox, delivery_address)
        with uow(store, outbox) as tx:
            with pytest.raises(AggregateNotFound):
                tx.get("nope")
            with pytest.raises(ConcurrencyConflict, match="already exists"):
                tx.add(Order.start("cust-1", delivery_address, order_id=order_id))


class TestOutboxAndInbox:
    def test_relay_publishes_in_order(self) -> None:
        bus, outbox, seen = InMemoryMessageBus(), Outbox(), []
        bus.subscribe("test.thing.v1", lambda m: seen.append(m.payload["n"]))
        outbox.add([msg(1), msg(2)])
        assert OutboxRelay(outbox, bus).flush() == 2
        assert seen == [1, 2]
        assert outbox.pending == ()

    def test_failure_keeps_message_and_stops(self) -> None:
        bus, outbox, attempts = InMemoryMessageBus(), Outbox(), []

        def flaky(m: Message) -> None:
            attempts.append(m.message_id)
            if len(attempts) == 1:
                raise RuntimeError("consumer down")

        bus.subscribe("test.thing.v1", flaky)
        outbox.add([msg(1), msg(2)])
        relay = OutboxRelay(outbox, bus)
        assert relay.flush() == 0
        assert isinstance(relay.last_error, RuntimeError)
        assert [m.message_id for m in outbox.pending] == ["m-1", "m-2"]
        assert relay.flush() == 2
        assert relay.last_error is None
        assert attempts == ["m-1", "m-1", "m-2"]

    def test_subscribers_receive_copies(self) -> None:
        bus, received = InMemoryMessageBus(), []
        bus.subscribe("test.thing.v1", received.append)
        original = msg(1)
        bus.publish(original)
        assert received[0] == original and received[0] is not original

    def test_inbox_deduplicates(self) -> None:
        inbox, calls = Inbox(), []
        assert inbox.process(msg(1), calls.append)
        assert not inbox.process(msg(1), calls.append)
        assert len(calls) == 1

    def test_inbox_retries_after_failure(self) -> None:
        inbox = Inbox()

        def boom(_: Message) -> None:
            raise RuntimeError("transient")

        with pytest.raises(RuntimeError):
            inbox.process(msg(1), boom)
        assert not inbox.has_processed("m-1")

    def test_inbox_dead_letters_poison(self) -> None:
        inbox = Inbox()

        def bad(_: Message) -> None:
            raise ValueError("cannot parse")

        assert not inbox.process(msg(1), bad, poison=(ValueError,))
        assert inbox.has_processed("m-1")
        assert inbox.dead_letters[0][1] == "cannot parse"
