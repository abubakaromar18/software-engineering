"""Fake "Acme Freight" legacy carrier API.

This stands in for a third-party HTTP service, so tests and the demo never
touch a network. It is deliberately awkward in the ways real legacy APIs
are: errors come back as data, fields are positional strings and weights are
in pounds.
"""

from __future__ import annotations

from dataclasses import dataclass, field
from decimal import Decimal, InvalidOperation
from typing import Any

MAX_FIELD = 35
MAX_PIECE_LB = Decimal("70")


@dataclass
class Consignment:
    ref: str
    consignee: list[str]
    pieces: list[dict[str, Any]]
    state: str = "OPEN"  # OPEN -> PICKED_UP -> DELIVERED, or VOID
    scans: list[str] = field(default_factory=list)


class FakeAcmeFreightApi:
    def __init__(self) -> None:
        self.consignments: dict[str, Consignment] = {}
        self.online = True
        self._sequence = 0

    def create_consignment(self, payload: dict[str, Any]) -> dict[str, Any]:
        self._ensure_online()
        consignee = payload.get("consignee")
        fields = consignee.split("|") if isinstance(consignee, str) else []
        if len(fields) != 6:
            return {"code": "ERR", "msg": "E101 BAD CONSIGNEE"}
        if any(len(f) > MAX_FIELD for f in fields) or not all(fields[i] for i in (0, 1, 3, 4, 5)):
            return {"code": "ERR", "msg": "E102 CONSIGNEE FIELD INVALID"}
        pieces = payload.get("pieces")
        if not isinstance(pieces, list) or not pieces:
            return {"code": "ERR", "msg": "E201 NO PIECES"}
        for piece in pieces:
            try:
                weight = Decimal(str(piece["wt_lb"]))
            except (KeyError, InvalidOperation, TypeError):
                return {"code": "ERR", "msg": "E202 BAD WEIGHT"}
            if weight <= 0 or weight > MAX_PIECE_LB:
                return {"code": "ERR", "msg": "E203 PIECE OVERWEIGHT"}

        self._sequence += 1
        ref = f"AF{self._sequence:07d}"
        self.consignments[ref] = Consignment(ref=ref, consignee=fields, pieces=pieces)
        return {"code": "OK", "ref": ref}

    def void_consignment(self, ref: str) -> dict[str, Any]:
        self._ensure_online()
        consignment = self.consignments.get(ref)
        if consignment is None:
            return {"code": "ERR", "msg": "E404 UNKNOWN REF"}
        if consignment.state != "OPEN":
            return {"code": "ERR", "msg": f"E409 CANNOT VOID {consignment.state}"}
        consignment.state = "VOID"
        return {"code": "OK"}

    def scan(self, ref: str, code: str, remark: str = "") -> dict[str, Any]:
        """Simulate a driver scan and return the webhook Acme would send."""
        consignment = self.consignments[ref]
        consignment.scans.append(code)
        consignment.state = {"PU": "PICKED_UP", "DLV": "DELIVERED"}.get(code, consignment.state)
        return {"ref": ref, "evt": code, "rmk": remark}

    def _ensure_online(self) -> None:
        if not self.online:
            raise ConnectionError("acme freight: connection refused")
