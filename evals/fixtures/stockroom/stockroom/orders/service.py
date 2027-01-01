from stockroom.catalog.product import clean_units
from stockroom.errors import OutOfStock, StockroomError
from stockroom.events import types
from stockroom.orders.model import OPEN
from stockroom.util.units import add_units, check_quantities


class OrderService:
    """Checks what people ask for and records it as events."""

    def __init__(self, record, catalog, availability, book, config):
        self._record = record
        self._catalog = catalog
        self._availability = availability
        self._book = book
        self._config = config

    def place(self, customer, items, mail=""):
        items = clean_units(items)
        check_quantities(items)
        needed = {}
        for sku, quantity in items.items():
            add_units(needed, self._catalog.units(sku, quantity))
        missing = self._availability.missing(needed)
        if missing:
            raise OutOfStock(*missing)
        number = str(self._config.first_order_number + len(self._book.all()))
        lines = [
            {"sku": sku, "quantity": quantity, "price": self._catalog.get(sku).price}
            for sku, quantity in items.items()
        ]
        self._record(types.ORDER_PLACED, {"order": number, "customer": customer, "mail": mail, "lines": lines})
        return number

    def ship(self, number, items=None):
        order = self._book.get(number)
        remaining = order.remaining()
        items = clean_units(items) if items is not None else remaining
        if not remaining:
            raise StockroomError(f"order {number} has nothing left to ship")
        check_quantities(items)
        for sku, quantity in items.items():
            if quantity > remaining.get(sku, 0):
                raise StockroomError(f"order {number}: {remaining.get(sku, 0)} of {sku} left to ship, not {quantity}")
        self._record(types.ORDER_SHIPPED, {"order": order.number, "lines": items})

    def cancel(self, number):
        order = self._book.get(number)
        if order.status != OPEN:
            raise StockroomError(f"order {number} is {order.status}")
        self._record(types.ORDER_CANCELLED, {"order": order.number, "lines": order.remaining()})

    def take_back(self, number, items, damaged=False):
        order = self._book.get(number)
        items = clean_units(items)
        check_quantities(items)
        for sku, quantity in items.items():
            if quantity > order.returnable(sku):
                raise StockroomError(f"order {number}: {order.returnable(sku)} of {sku} can come back, not {quantity}")
        self._record(types.ITEMS_RETURNED, {"order": order.number, "lines": items, "damaged": damaged})
