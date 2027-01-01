from stockroom.catalog.product import clean_sku
from stockroom.catalog.search import search
from stockroom.util.money import format_cents


class Storefront:
    """What visitors of the shop see."""

    def __init__(self, catalog, availability, cache, config):
        self._catalog = catalog
        self._availability = availability
        self._cache = cache
        self._config = config

    def page(self, sku):
        sku = clean_sku(sku)
        return self._cache.get(sku, lambda: self._build(sku))

    def results(self, text):
        return [self.page(product.sku) for product in search(self._catalog, text)]

    def _build(self, sku):
        product = self._catalog.get(sku)
        available = self._availability.available(sku)
        page = {
            "sku": product.sku,
            "name": product.name,
            "price": format_cents(product.price),
            "available": available,
            "stock": self._stock_text(available),
        }
        if product.is_bundle:
            page["contents"] = [f"{each} x {self._catalog.get(part).name}" for part, each in product.contents.items()]
        return page

    def _stock_text(self, available):
        if not available:
            return "sold out"
        if available > self._config.low_stock_display:
            return "in stock"
        return f"only {available} left"
