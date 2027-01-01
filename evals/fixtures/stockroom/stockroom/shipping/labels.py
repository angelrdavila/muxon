import re

WIDTH = 32


def label(order, grams, shop_name):
    """The text of a parcel label."""
    lines = [
        _fit(shop_name),
        "-" * WIDTH,
        _fit(order.customer),
        f"{'Order ' + order.number:<{WIDTH - 10}}{grams / 1000:>7.2f} kg",
        "*" + re.sub(r"[^0-9A-Z]", "", order.number.upper()).rjust(10, "0") + "*",
    ]
    return "\n".join(lines)


def _fit(text):
    return text if len(text) <= WIDTH else text[: WIDTH - 1] + "…"
