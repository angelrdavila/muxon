from stockroom.events.bus import Projection


class Reservations(Projection):
    """Units that open orders still wait for, per product."""

    name = "reservations"

    def __init__(self, catalog):
        self._catalog = catalog
        self._reserved = {}

    def on_order_placed(self, data):
        for line in data["lines"]:
            self._change(line["sku"], line["quantity"])

    def on_order_shipped(self, data):
        self._release(data["lines"])

    def on_order_cancelled(self, data):
        self._release(data["lines"])

    def reserved(self, sku):
        return self._reserved.get(sku, 0)

    def _release(self, lines):
        for sku, quantity in lines.items():
            self._change(sku, -quantity)

    def _change(self, sku, quantity):
        for part, units in self._catalog.units(sku, quantity).items():
            self._reserved[part] = max(0, self.reserved(part) + units)

    def state(self):
        return dict(self._reserved)

    def restore(self, state):
        self._reserved = dict(state)
