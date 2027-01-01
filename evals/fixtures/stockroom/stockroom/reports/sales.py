from stockroom.util.units import add_units, without_zeros


def sales_rows(catalog, book):
    """(sku, units sold) of every single product that was sold."""
    sold = {}
    for order in book.all():
        for line in order.lines.values():
            add_units(sold, catalog.units(line.sku, line.shipped - line.returned))
    return list(without_zeros(sold).items())
