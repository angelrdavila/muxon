from dataclasses import asdict, dataclass

OPEN = "open"
SHIPPED = "shipped"
CANCELLED = "cancelled"


@dataclass
class OrderLine:
    """One product or bundle of an order. The price stays what it was."""

    sku: str
    quantity: int
    price: int
    shipped: int = 0
    returned: int = 0


@dataclass
class Order:
    number: str
    customer: str
    mail: str
    lines: dict
    cancelled: bool = False

    @property
    def status(self):
        if self.cancelled:
            return CANCELLED
        return OPEN if self.remaining() else SHIPPED

    @property
    def total(self):
        return sum(line.quantity * line.price for line in self.lines.values())

    def remaining(self):
        """Pieces that still have to be shipped, per SKU."""
        if self.cancelled:
            return {}
        return {sku: line.quantity - line.shipped for sku, line in self.lines.items() if line.quantity > line.shipped}

    def returnable(self, sku):
        line = self.lines.get(sku)
        return line.shipped - line.returned if line else 0

    def to_dict(self):
        return {
            "number": self.number,
            "customer": self.customer,
            "mail": self.mail,
            "lines": [asdict(line) for line in self.lines.values()],
            "cancelled": self.cancelled,
        }

    @classmethod
    def from_dict(cls, raw):
        lines = {line["sku"]: OrderLine(**line) for line in raw["lines"]}
        return cls(raw["number"], raw["customer"], raw["mail"], lines, raw["cancelled"])
