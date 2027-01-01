from stockroom.util.money import format_cents
from stockroom.util.text import count


def order_placed(order, catalog):
    lines = [f"{line.quantity} x {catalog.get(line.sku).name}, {format_cents(line.price)}" for line in order.lines.values()]
    return f"Thank you for order {order.number}", "\n".join([*lines, f"Total {format_cents(order.total)}"])


def order_shipped(order, units, catalog):
    lines = [f"{quantity} x {catalog.get(sku).name}" for sku, quantity in units.items()]
    left = sum(order.remaining().values())
    if left:
        lines.append(f"{count(left, 'item')} will follow")
    return f"Order {order.number} is on its way", "\n".join(lines)


def order_cancelled(order):
    return f"Order {order.number} was cancelled", "You won't be charged for what we haven't sent."


def reorder(rows):
    lines = [f"{row.sku} {row.name}: {row.available} available, level {row.level}" for row in rows]
    return f"Reorder {count(len(rows), 'product')}", "\n".join(lines)
