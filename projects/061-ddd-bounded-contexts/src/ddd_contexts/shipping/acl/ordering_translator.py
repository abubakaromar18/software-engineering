"""Anti-corruption layer: Ordering's published language -> Shipping commands.

Ordering thinks in customers, prices and free-text street addresses. Shipping
needs weights and courier-shaped addresses. The translation happens here so
Ordering's vocabulary never leaks into Shipping's domain model:

* ``order_id`` becomes an opaque ``order_ref``;
* the free-text ``street`` is split into address lines;
* each ``sku`` is looked up in Shipping's own parcel-spec catalogue, because
  Ordering does not (and should not) know what things weigh;
* prices, totals and customer ids are dropped on purpose.
"""

from __future__ import annotations

from collections.abc import Mapping
from typing import Any

from ddd_contexts.platform.messaging import Message, TranslationError, require
from ddd_contexts.shared_kernel.domain import DomainError
from ddd_contexts.shipping.application.ports import CancelShipment, ParcelSpecCatalog, ScheduleShipment
from ddd_contexts.shipping.domain.model import Address, Item

ORDER_PLACED_V1 = "ordering.order_placed.v1"
ORDER_CANCELLED_V1 = "ordering.order_cancelled.v1"
SUBSCRIBED_TYPES = (ORDER_PLACED_V1, ORDER_CANCELLED_V1)


class OrderingTranslator:
    def __init__(self, catalog: ParcelSpecCatalog) -> None:
        self._catalog = catalog

    def translate(self, message: Message) -> ScheduleShipment | CancelShipment:
        payload = message.payload
        if message.type == ORDER_PLACED_V1:
            return self._schedule(payload)
        if message.type == ORDER_CANCELLED_V1:
            return CancelShipment(order_ref=require(payload, "order_id", str), reason=require(payload, "reason", str))
        raise TranslationError(f"Shipping does not understand {message.type!r}")

    def _schedule(self, payload: Mapping[str, Any]) -> ScheduleShipment:
        order_ref = require(payload, "order_id", str)
        destination = self._address(require(payload, "ship_to", dict))
        lines = require(payload, "lines", list)
        if not lines:
            raise TranslationError(f"order {order_ref} has no lines")
        items = tuple(self._item(line) for line in lines)
        return ScheduleShipment(order_ref=order_ref, destination=destination, items=items)

    @staticmethod
    def _address(raw: Mapping[str, Any]) -> Address:
        street = require(raw, "street", str)
        lines = tuple(part.strip() for part in street.replace("\n", ",").split(",") if part.strip())
        try:
            return Address(
                name=require(raw, "recipient", str),
                lines=lines,
                city=require(raw, "city", str),
                postcode=require(raw, "postal_code", str).upper(),
                country_code=require(raw, "country", str).upper(),
            )
        except DomainError as exc:
            raise TranslationError(f"unusable delivery address: {exc}") from exc

    def _item(self, line: Any) -> Item:
        if not isinstance(line, dict):
            raise TranslationError("order line must be an object")
        sku = require(line, "sku", str)
        weight = self._catalog.unit_weight(sku)
        if weight is None:
            raise TranslationError(f"no parcel spec for SKU {sku}")
        try:
            return Item(sku=sku, unit_weight=weight, quantity=require(line, "quantity", int))
        except DomainError as exc:
            raise TranslationError(str(exc)) from exc
