from dataclasses import dataclass

from stockroom.events import types
from stockroom.inventory.reorder import reorder_list
from stockroom.notify import templates
from stockroom.util.units import add_units, without_zeros


@dataclass(frozen=True)
class Mail:
    to: str
    subject: str
    text: str


class Outbox:
    """Writes the mails that follow from events. Something else sends them."""

    def __init__(self, catalog, availability, book, config):
        self._catalog = catalog
        self._availability = availability
        self._book = book
        self._config = config
        self._reported = set()
        self.mails = []

    def handle(self, event):
        if event.type == types.ORDER_PLACED:
            order = self._book.get(event.data["order"])
            self._send(order.mail, templates.order_placed(order, self._catalog))
        elif event.type == types.ORDER_SHIPPED:
            order = self._book.get(event.data["order"])
            units = self._parcel(event.data["lines"])
            self._send(order.mail, templates.order_shipped(order, units, self._catalog))
        elif event.type == types.ORDER_CANCELLED:
            order = self._book.get(event.data["order"])
            self._send(order.mail, templates.order_cancelled(order))
        self._check_reorders()

    def _parcel(self, lines):
        units = {}
        for sku, quantity in lines.items():
            add_units(units, self._catalog.units(sku, quantity))
        return without_zeros(units)

    def _check_reorders(self):
        """Tell the buyer once when a product gets low, and again after a refill."""
        rows = reorder_list(self._catalog, self._availability)
        new = [row for row in rows if row.sku not in self._reported]
        self._reported = {row.sku for row in rows}
        if new:
            self._send(self._config.buyer_mail, templates.reorder(new))

    def _send(self, to, content):
        if to:
            self.mails.append(Mail(to, *content))
