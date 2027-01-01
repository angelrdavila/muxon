"""Arithmetic on ``{sku: quantity}`` dicts."""

from stockroom.errors import StockroomError


def add_units(total, units, times=1):
    """Add units to total in place, and return it."""
    for sku, quantity in units.items():
        total[sku] = total.get(sku, 0) + quantity * times
    return total


def without_zeros(units):
    return {sku: quantity for sku, quantity in sorted(units.items()) if quantity}


def check_quantities(units):
    if not units:
        raise StockroomError("no products given")
    for sku, quantity in units.items():
        if isinstance(quantity, bool) or not isinstance(quantity, int) or quantity < 1:
            raise StockroomError(f"{sku}: the quantity must be a whole number above 0")
