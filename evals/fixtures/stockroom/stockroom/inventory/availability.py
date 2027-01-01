from dataclasses import dataclass


@dataclass(frozen=True)
class StockLevel:
    on_hand: int
    reserved: int
    available: int


class Availability:
    """What can be sold right now."""

    def __init__(self, catalog, ledger, reservations):
        self._catalog = catalog
        self._ledger = ledger
        self._reservations = reservations

    def level(self, sku):
        """The stock of a single product."""
        sku = self._catalog.get(sku).sku
        on_hand = self._ledger.on_hand(sku)
        reserved = self._reservations.reserved(sku)
        return StockLevel(on_hand, reserved, max(0, on_hand - reserved))

    def available(self, sku):
        """How many pieces of a product or bundle can be sold."""
        return min(self.level(part).available // each for part, each in self._catalog.units(sku).items())

    def missing(self, units):
        """The first product that can't cover units, as (sku, wanted, available)."""
        for sku, wanted in sorted(units.items()):
            available = self.level(sku).available
            if available < wanted:
                return sku, wanted, available
        return None
