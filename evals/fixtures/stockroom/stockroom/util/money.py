import re

from stockroom.errors import StockroomError

_AMOUNT = re.compile(r"(\d+)(?:\.(\d{2}))?")


def parse_cents(text):
    """Turn "12.50" or "12" into cents."""
    match = _AMOUNT.fullmatch(text.strip())
    if not match:
        raise StockroomError(f"not an amount: {text!r}")
    return int(match[1]) * 100 + int(match[2] or 0)


def format_cents(cents):
    sign = "-" if cents < 0 else ""
    return f"{sign}{abs(cents) // 100}.{abs(cents) % 100:02d}"
