"""Scripted walkthrough: ``python -m ddd_contexts``."""

from __future__ import annotations

import logging

from ddd_contexts.bootstrap import System, build_system
from ddd_contexts.ordering.domain.model import DeliveryAddress
from ddd_contexts.platform.messaging import Message


def _show_messages(title: str, messages: tuple[Message, ...]) -> None:
    print(f"  {title}:")
    for message in messages:
        print(f"    -> {message.type}")


def _status(system: System, order_id: str) -> str:
    order = system.ordering.get_order(order_id)
    shipment = system.shipping.find_by_order(order_id)
    shipment_text = "none" if shipment is None else f"{shipment.status} {shipment.tracking_number or ''}".strip()
    return f"order={order.status:<10} shipment={shipment_text}"


def main() -> None:
    logging.basicConfig(level=logging.WARNING, format="  [log] %(levelname)s %(message)s")
    system = build_system()
    address = DeliveryAddress("Ada Lovelace", "12 Analytical Way, Flat 3", "London", "nw1 6xe", "GB")

    print("# 1. Ordering: place an order (prices and customers live here)")
    order_id = system.ordering.start_order("cust-ada", address)
    system.ordering.add_line(order_id, "KETTLE-03", 2, "39.90")
    system.ordering.add_line(order_id, "DUMBBELL-10", 2, "24.50")
    system.ordering.add_line(order_id, "MUG-001", 4, "8.00")
    system.ordering.place_order(order_id)
    order = system.ordering.get_order(order_id)
    for line in order.lines:
        print(f"  {line.sku:<12} {line.quantity:>2} x {line.unit_price:>10} = {line.subtotal}")
    print(f"  total {order.total}")
    _show_messages("ordering outbox", system.ordering_outbox.pending)

    print("\n# 2. Relay -> Shipping ACL translates and books with the legacy carrier")
    system.pump()
    shipment = system.shipping.find_by_order(order_id)
    assert shipment is not None
    print(f"  shipment {shipment.shipment_id} parcels={', '.join(shipment.parcel_weights)}")
    consignment = system.carrier_api.consignments[shipment.tracking_number or ""]
    print(f"  acme consignee  {'|'.join(consignment.consignee)}")
    print(f"  acme pieces     {[p['wt_lb'] + ' lb' for p in consignment.pieces]}")
    print(f"  {_status(system, order_id)}")

    print("\n# 3. Carrier scans flow back through both ACLs")
    ref = shipment.tracking_number or ""
    for code in ("PU", "INF", "DLV"):
        system.carrier_webhook(system.carrier_api.scan(ref, code))
        system.pump()
        print(f"  scan {code:<3} -> {_status(system, order_id)}")

    print("\n# 4. Redelivered messages are ignored by the inbox")
    replay = system.ordering_outbox.published[0]
    system.bus.publish(replay)
    again = system.shipping.find_by_order(order_id)
    same = again is not None and again.shipment_id == shipment.shipment_id
    print(f"  replayed {replay.type}; still exactly one shipment: {same}")

    print("\n# 5. Cancellation race: the customer cancels after pick-up")
    late = system.ordering.start_order("cust-ada", address)
    system.ordering.add_line(late, "TEE-002", 1, "15.00")
    system.ordering.place_order(late)
    system.pump()
    late_ref = system.shipping.find_by_order(late)
    assert late_ref is not None and late_ref.tracking_number
    system.carrier_webhook(system.carrier_api.scan(late_ref.tracking_number, "PU"))
    system.ordering.cancel_order(late, "changed my mind")
    system.pump()
    print(f"  {_status(system, late)}")
    print(f"  shipping late cancellations: {system.shipping_subscriber.late_cancellations}")
    print(f"  ordering conflicts:          {[c[1] for c in system.ordering_subscriber.conflicts]}")

    print("\n# 6. Poison message: an item no parcel can hold is dead-lettered")
    heavy = system.ordering.start_order("cust-ada", address)
    system.ordering.add_line(heavy, "ANVIL-50", 1, "999.00")
    system.ordering.place_order(heavy)
    system.pump()
    for message, reason in system.shipping_subscriber.inbox.dead_letters:
        print(f"  dead letter {message.type}: {reason}")


if __name__ == "__main__":
    main()
