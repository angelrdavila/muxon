from pathlib import Path

from stockroom.catalog.catalog import Catalog
from stockroom.catalog.importer import read_products
from stockroom.catalog.product import clean_sku, clean_units
from stockroom.clock import SystemClock, stamp
from stockroom.config import load_config
from stockroom.errors import StockroomError
from stockroom.events import snapshot, types
from stockroom.events.bus import Bus
from stockroom.events.log import EventLog
from stockroom.inventory.availability import Availability
from stockroom.inventory.ledger import Ledger
from stockroom.inventory.reorder import reorder_list
from stockroom.inventory.reservations import Reservations
from stockroom.notify.outbox import Outbox
from stockroom.orders.book import OrderBook
from stockroom.orders.service import OrderService
from stockroom.reports.sales import sales_rows
from stockroom.reports.stock import stock_rows
from stockroom.shipping.labels import label
from stockroom.shipping.packer import Packer
from stockroom.shipping.rates import rate
from stockroom.storefront.cache import PageCache
from stockroom.storefront.pages import Storefront
from stockroom.util.units import check_quantities


class App:
    """One shop. Everything outside this package goes through these methods."""

    def __init__(self, folder, clock=None):
        self.folder = Path(folder)
        self.config = load_config(folder)
        self._clock = clock or SystemClock()
        self._log = EventLog(folder)
        self._bus = Bus()

        self._catalog = Catalog()
        self._ledger = Ledger(self._catalog)
        self._reservations = Reservations(self._catalog)
        self._book = OrderBook()
        self._projections = [self._catalog, self._ledger, self._reservations, self._book]
        for projection in self._projections:
            self._bus.add_projection(projection)

        self._availability = Availability(self._catalog, self._ledger, self._reservations)
        self._packer = Packer(self._catalog, self.config)
        self._orders = OrderService(self._record, self._catalog, self._availability, self._book, self.config)
        cache = PageCache()
        self._storefront = Storefront(self._catalog, self._availability, cache, self.config)
        self._outbox = Outbox(self._catalog, self._availability, self._book, self.config)
        self._bus.add_listener(cache)
        self._bus.add_listener(self._outbox)

        for event in self._log.after(snapshot.load(folder, self._log.last_seq, self._projections)):
            self._bus.replay(event)

    def _record(self, type, data):
        self._bus.publish(self._log.append(stamp(self._clock.now()), type, data))

    def save_snapshot(self):
        snapshot.save(self.folder, self._log.last_seq, self._projections)

    # Catalog

    def add_product(self, sku, name, price, grams=0, category="", reorder_level=0):
        sku = clean_sku(sku)
        if sku in self._catalog:
            raise StockroomError(f"{sku} exists already")
        self._record(
            types.PRODUCT_ADDED,
            {"sku": sku, "name": name, "price": price, "grams": grams, "category": category, "reorder_level": reorder_level},
        )

    def import_products(self, path):
        """Add the products of a CSV file, and return how many there were."""
        products = read_products(path)
        skus = [product["sku"] for product in products]
        for sku in skus:
            if sku in self._catalog or skus.count(sku) > 1:
                raise StockroomError(f"{sku} exists already")
        for product in products:
            self.add_product(**product)
        return len(products)

    def set_bundle(self, sku, name, price, contents, category=""):
        """Add a bundle, or change one. Contents are ``{sku: quantity}``."""
        sku = clean_sku(sku)
        contents = clean_units(contents)
        check_quantities(contents)
        if sku in self._catalog and not self._catalog.get(sku).is_bundle:
            raise StockroomError(f"{sku} is not a bundle")
        self._catalog.check_contents(sku, contents)
        self._record(
            types.BUNDLE_SET,
            {"sku": sku, "name": name, "price": price, "category": category, "contents": contents},
        )

    def change_price(self, sku, price):
        self._record(types.PRICE_CHANGED, {"sku": self._catalog.get(sku).sku, "price": price})

    # Warehouse

    def receive(self, sku, quantity, reference=""):
        check_quantities({sku: quantity})
        self._record(types.STOCK_RECEIVED, {"sku": self._single(sku), "quantity": quantity, "reference": reference})

    def count(self, sku, quantity):
        if quantity < 0:
            raise StockroomError(f"{sku}: a count can't be below 0")
        self._record(types.STOCK_COUNTED, {"sku": self._single(sku), "quantity": quantity})

    def stock(self, sku):
        """On hand, reserved and available units of a single product."""
        return self._availability.level(self._single(sku))

    def reorders(self):
        return reorder_list(self._catalog, self._availability)

    def _single(self, sku):
        product = self._catalog.get(sku)
        if product.is_bundle:
            raise StockroomError(f"{product.sku} is a bundle and has no stock of its own")
        return product.sku

    # Orders

    def place_order(self, customer, items, mail=""):
        """Place an order for ``{sku: quantity}`` and return its number."""
        return self._orders.place(customer, items, mail)

    def ship(self, number, items=None):
        """Ship items of an order, or everything that is left."""
        self._orders.ship(number, items)

    def cancel(self, number):
        self._orders.cancel(number)

    def take_back(self, number, items, damaged=False):
        self._orders.take_back(number, items, damaged)

    def order(self, number):
        """Customer, status, total and lines of an order."""
        order = self._book.get(number)
        return {
            "number": order.number,
            "customer": order.customer,
            "status": order.status,
            "total": order.total,
            "lines": [
                {"sku": line.sku, "quantity": line.quantity, "price": line.price, "shipped": line.shipped, "returned": line.returned}
                for line in order.lines.values()
            ],
        }

    def pick_list(self, number):
        return self._packer.pick_list(self._book.get(number))

    def parcel_grams(self, number):
        return self._packer.parcel_grams(self._book.get(number))

    def parcel_label(self, number):
        return label(self._book.get(number), self.parcel_grams(number), self.config.shop_name)

    def shipping_rate(self, number, country):
        return rate(self.parcel_grams(number), country)

    # Storefront, mails and reports

    def page(self, sku):
        return self._storefront.page(sku)

    def search(self, text):
        return self._storefront.results(text)

    def mails(self):
        return list(self._outbox.mails)

    def stock_report(self):
        return stock_rows(self._catalog, self._availability)

    def sales_report(self):
        return sales_rows(self._catalog, self._book)
