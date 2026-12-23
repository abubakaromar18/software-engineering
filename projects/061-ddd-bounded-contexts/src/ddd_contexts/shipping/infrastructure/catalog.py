"""Parcel-spec catalogue adapter (would be a warehouse database in production)."""

from __future__ import annotations

from collections.abc import Mapping

from ddd_contexts.shipping.domain.model import Weight


class InMemoryParcelSpecCatalog:
    """Implements ``ParcelSpecCatalog`` from a mapping of SKU to grams."""

    def __init__(self, grams_by_sku: Mapping[str, int]) -> None:
        self._weights = {sku: Weight(grams) for sku, grams in grams_by_sku.items()}

    def unit_weight(self, sku: str) -> Weight | None:
        return self._weights.get(sku)
