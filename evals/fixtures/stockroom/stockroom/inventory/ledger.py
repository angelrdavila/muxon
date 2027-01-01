from stockroom.events.bus import Projection
from stockroom.util.units import add_units


class Ledger(Projection):
    """Units on hand in the warehouse, per product."""

    name = "ledger"

    def __init__(self, catalog):
        self._catalog = catalog
        self._on_hand = {}

    def on_stock_received(self, data):
        add_units(self._on_hand, {data["sku"]: data["quantity"]})

    def on_stock_counted(self, data):
        self._on_hand[data["sku"]] = data["quantity"]

    def on_order_shipped(self, data):
        for sku, quantity in data["lines"].items():
            add_units(self._on_hand, self._catalog.units(sku, quantity), -1)

    def on_items_returned(self, data):
        if data.get("damaged"):
            return
        for sku, quantity in data["lines"].items():
            add_units(self._on_hand, self._catalog.units(sku, quantity))

    def on_hand(self, sku):
        return self._on_hand.get(sku, 0)

    def state(self):
        return dict(self._on_hand)

    def restore(self, state):
        self._on_hand = dict(state)
