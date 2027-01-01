from dataclasses import dataclass


@dataclass(frozen=True)
class Reorder:
    sku: str
    name: str
    available: int
    level: int


def reorder_list(catalog, availability):
    """Products at or below their reorder level, the emptiest first."""
    rows = []
    for product in catalog.singles():
        if not product.reorder_level:
            continue
        available = availability.level(product.sku).available
        if available <= product.reorder_level:
            rows.append(Reorder(product.sku, product.name, available, product.reorder_level))
    return sorted(rows, key=lambda row: (row.available, row.sku))
