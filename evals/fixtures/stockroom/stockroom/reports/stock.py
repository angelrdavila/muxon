def stock_rows(catalog, availability):
    """(sku, on hand, reserved, available) of every single product."""
    rows = []
    for product in catalog.singles():
        level = availability.level(product.sku)
        rows.append((product.sku, level.on_hand, level.reserved, level.available))
    return rows
