import csv

from stockroom.catalog.product import clean_sku
from stockroom.errors import StockroomError
from stockroom.util.money import parse_cents

REQUIRED = ("sku", "name", "price")


def read_products(path):
    """Read new products from a CSV file with a header row.

    Nothing is returned when a row is wrong, so an import is all or nothing.
    """
    with open(path, encoding="utf-8-sig", newline="") as file:
        reader = csv.DictReader(file)
        missing = [name for name in REQUIRED if name not in (reader.fieldnames or [])]
        if missing:
            raise StockroomError(f"missing column {', '.join(missing)}")
        return [_row(reader.line_num, row) for row in reader]


def _row(number, row):
    try:
        product = {
            "sku": clean_sku(row["sku"] or ""),
            "name": (row["name"] or "").strip(),
            "price": parse_cents(row["price"] or ""),
            "grams": int(row.get("grams") or 0),
            "category": (row.get("category") or "").strip(),
            "reorder_level": int(row.get("reorder_level") or 0),
        }
    except (ValueError, StockroomError) as error:
        raise StockroomError(f"row {number}: {error}") from error
    if not product["sku"] or not product["name"]:
        raise StockroomError(f"row {number}: a product needs a SKU and a name")
    return product
