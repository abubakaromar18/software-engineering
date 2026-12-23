"""Anti-corruption layer around a legacy carrier API ("Acme Freight").

Acme's model is foreign to ours in every way: one pipe-delimited consignee
string, weights in pounds, 35-character field limits, cryptic status codes
and errors returned as data instead of raised. This adapter implements
Shipping's ``CarrierGateway`` port and translates in both directions, so the
Shipping domain never sees any of it. Replacing Acme means writing a new
adapter, with no change to the domain.
"""

from __future__ import annotations

from collections.abc import Mapping, Sequence
from decimal import ROUND_UP, Decimal
from typing import Any, Protocol

from ddd_contexts.platform.messaging import TranslationError, require
from ddd_contexts.shipping.application.ports import (
    CarrierRejected,
    CarrierUnavailable,
    CarrierUpdate,
    TrackingStatus,
)
from ddd_contexts.shipping.domain.model import Address, Parcel, Weight

GRAMS_PER_POUND = Decimal("453.59237")
FIELD_LIMIT = 35

# Acme scan codes -> our tracking vocabulary. Informational scans map to None.
_SCAN_CODES: dict[str, TrackingStatus | None] = {
    "PU": TrackingStatus.DISPATCHED,  # picked up
    "DLV": TrackingStatus.DELIVERED,
    "EXC": TrackingStatus.EXCEPTION,
    "INF": None,  # "in transit" chatter we do not model
}


class AcmeFreightClient(Protocol):
    """The legacy API exactly as Acme exposes it."""

    def create_consignment(self, payload: dict[str, Any]) -> dict[str, Any]: ...

    def void_consignment(self, ref: str) -> dict[str, Any]: ...


def pounds(weight: Weight) -> Decimal:
    """Grams to pounds, rounded up: under-declaring weight earns a surcharge."""
    return (Decimal(weight.grams) / GRAMS_PER_POUND).quantize(Decimal("0.01"), rounding=ROUND_UP)


def consignee_field(destination: Address) -> str:
    """NAME|ADDR1|ADDR2|CITY|ZIP|CC with Acme's field rules applied."""
    line1, *rest = destination.lines
    fields = [
        destination.name,
        line1,
        ", ".join(rest),
        destination.city,
        destination.postcode,
        destination.country_code,
    ]
    return "|".join(_clean(field) for field in fields)


def _clean(value: str) -> str:
    # '|' is Acme's separator, so it cannot appear inside a field.
    return value.replace("|", "/").strip()[:FIELD_LIMIT]


class AcmeFreightAdapter:
    def __init__(self, client: AcmeFreightClient) -> None:
        self._client = client

    @property
    def name(self) -> str:
        return "acme-freight"

    def book(self, destination: Address, parcels: Sequence[Parcel]) -> str:
        payload = {
            "svc": "STD",
            "consignee": consignee_field(destination),
            "pieces": [{"wt_lb": str(pounds(p.weight)), "qty": sum(n for _, n in p.contents)} for p in parcels],
        }
        response = self._call(self._client.create_consignment, payload)
        ref = response.get("ref")
        if not isinstance(ref, str) or not ref:
            raise CarrierRejected("carrier accepted the booking but returned no reference")
        return ref

    def cancel(self, tracking_number: str) -> None:
        self._call(self._client.void_consignment, tracking_number)

    @staticmethod
    def translate_webhook(payload: Mapping[str, Any]) -> CarrierUpdate | None:
        """Turn an Acme scan notification into a Shipping ``CarrierUpdate``."""
        ref = require(payload, "ref", str)
        code = require(payload, "evt", str)
        if code not in _SCAN_CODES:
            raise TranslationError(f"unknown Acme scan code {code!r}")
        status = _SCAN_CODES[code]
        if status is None:
            return None
        remark = payload.get("rmk")
        return CarrierUpdate(tracking_number=ref, status=status, note=remark if isinstance(remark, str) else "")

    @staticmethod
    def _call(operation: Any, argument: Any) -> dict[str, Any]:
        try:
            response = operation(argument)
        except (ConnectionError, TimeoutError) as exc:
            raise CarrierUnavailable(str(exc)) from exc
        code = response.get("code")
        if code == "OK":
            return dict(response)
        if code == "BUSY":
            raise CarrierUnavailable("carrier is busy")
        raise CarrierRejected(str(response.get("msg", code)))
