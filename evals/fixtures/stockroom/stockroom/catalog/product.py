from dataclasses import asdict, dataclass, field


@dataclass
class Product:
    sku: str
    name: str
    price: int
    grams: int = 0
    category: str = ""
    reorder_level: int = 0
    contents: dict = field(default_factory=dict)

    @property
    def is_bundle(self):
        return bool(self.contents)

    def to_dict(self):
        return asdict(self)


def clean_sku(sku):
    return sku.strip().upper()


def clean_units(units):
    """Clean the SKUs of a ``{sku: quantity}`` dict. Repeated ones are added up."""
    result = {}
    for sku, quantity in units.items():
        sku = clean_sku(sku)
        result[sku] = result[sku] + quantity if sku in result else quantity
    return result
