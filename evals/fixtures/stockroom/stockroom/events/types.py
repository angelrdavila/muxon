from dataclasses import dataclass

PRODUCT_ADDED = "product_added"  # sku, name, price, grams, category, reorder_level
PRICE_CHANGED = "price_changed"  # sku, price
BUNDLE_SET = "bundle_set"  # sku, name, price, category, contents {sku: quantity}
STOCK_RECEIVED = "stock_received"  # sku, quantity, reference
STOCK_COUNTED = "stock_counted"  # sku, quantity
ORDER_PLACED = "order_placed"  # order, customer, mail, lines [{sku, quantity, price}]
ORDER_SHIPPED = "order_shipped"  # order, lines {sku: quantity}
ORDER_CANCELLED = "order_cancelled"  # order, lines {sku: quantity} that weren't shipped
ITEMS_RETURNED = "items_returned"  # order, lines {sku: quantity}, damaged

ALL = frozenset(
    {
        PRODUCT_ADDED,
        PRICE_CHANGED,
        BUNDLE_SET,
        STOCK_RECEIVED,
        STOCK_COUNTED,
        ORDER_PLACED,
        ORDER_SHIPPED,
        ORDER_CANCELLED,
        ITEMS_RETURNED,
    }
)


@dataclass(frozen=True)
class Event:
    seq: int
    at: str
    type: str
    data: dict
