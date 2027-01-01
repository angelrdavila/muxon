from stockroom.catalog.product import Product, clean_sku
from stockroom.errors import StockroomError, UnknownProduct
from stockroom.events.bus import Projection
from stockroom.util.units import add_units


class Catalog(Projection):
    name = "catalog"

    def __init__(self):
        self._products = {}

    def on_product_added(self, data):
        self._products[data["sku"]] = Product(
            sku=data["sku"],
            name=data["name"],
            price=data["price"],
            grams=data.get("grams", 0),
            category=data.get("category", ""),
            reorder_level=data.get("reorder_level", 0),
        )

    def on_price_changed(self, data):
        self._products[data["sku"]].price = data["price"]

    def on_bundle_set(self, data):
        self._products[data["sku"]] = Product(
            sku=data["sku"],
            name=data["name"],
            price=data["price"],
            category=data.get("category", ""),
            contents=dict(data["contents"]),
        )

    def __contains__(self, sku):
        return clean_sku(sku) in self._products

    def get(self, sku):
        sku = clean_sku(sku)
        if sku not in self._products:
            raise UnknownProduct(sku)
        return self._products[sku]

    def all(self):
        return [self._products[sku] for sku in sorted(self._products)]

    def singles(self):
        return [product for product in self.all() if not product.is_bundle]

    def units(self, sku, quantity=1):
        """The single products that make up a quantity of a product or bundle."""
        product = self.get(sku)
        if not product.is_bundle:
            return {product.sku: quantity}
        total = {}
        for part, each in product.contents.items():
            add_units(total, self.units(part), each * quantity)
        return total

    def grams(self, sku):
        """What one piece weighs. A bundle weighs as much as its contents."""
        product = self.get(sku)
        if not product.is_bundle:
            return product.grams
        return sum(self.grams(part) * each for part, each in product.contents.items())

    def check_contents(self, sku, contents):
        """Refuse contents that don't exist or that would contain the bundle itself."""
        for part in contents:
            if part == sku or self._contains(self.get(part), sku):
                raise StockroomError(f"{sku} can't contain itself")

    def _contains(self, product, sku):
        return any(part == sku or self._contains(self.get(part), sku) for part in product.contents)

    def state(self):
        return [product.to_dict() for product in self.all()]

    def restore(self, state):
        self._products = {raw["sku"]: Product(**raw) for raw in state}
