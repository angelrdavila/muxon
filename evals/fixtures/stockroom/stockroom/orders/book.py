from stockroom.errors import UnknownOrder
from stockroom.events.bus import Projection
from stockroom.orders.model import Order, OrderLine


class OrderBook(Projection):
    """Every order and how far it is."""

    name = "orders"

    def __init__(self):
        self._orders = {}

    def on_order_placed(self, data):
        lines = {line["sku"]: OrderLine(line["sku"], line["quantity"], line["price"]) for line in data["lines"]}
        self._orders[data["order"]] = Order(data["order"], data["customer"], data.get("mail", ""), lines)

    def on_order_shipped(self, data):
        order = self._orders[data["order"]]
        for sku, quantity in data["lines"].items():
            order.lines[sku].shipped += quantity

    def on_order_cancelled(self, data):
        self._orders[data["order"]].cancelled = True

    def on_items_returned(self, data):
        order = self._orders[data["order"]]
        for sku, quantity in data["lines"].items():
            order.lines[sku].returned += quantity

    def get(self, number):
        number = str(number)
        if number not in self._orders:
            raise UnknownOrder(number)
        return self._orders[number]

    def all(self):
        return list(self._orders.values())

    def state(self):
        return [order.to_dict() for order in self._orders.values()]

    def restore(self, state):
        self._orders = {raw["number"]: Order.from_dict(raw) for raw in state}
