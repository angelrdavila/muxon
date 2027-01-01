from stockroom.util.units import add_units, without_zeros


class Packer:
    """What goes into the parcels of an order."""

    def __init__(self, catalog, config):
        self._catalog = catalog
        self._config = config

    def pick_list(self, order):
        """The products that still have to be packed, per SKU."""
        total = {}
        for sku, quantity in order.remaining().items():
            add_units(total, self._catalog.units(sku, quantity))
        return without_zeros(total)

    def parcel_grams(self, order):
        """The weight of everything on the pick list and of the box."""
        goods = sum(self._catalog.grams(sku) * quantity for sku, quantity in order.remaining().items())
        return goods + self._config.box_grams if goods else 0
