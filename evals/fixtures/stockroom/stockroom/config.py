import json
from dataclasses import dataclass
from pathlib import Path

from stockroom.errors import StockroomError


@dataclass(frozen=True)
class Config:
    shop_name: str = "The Copper Shop"
    buyer_mail: str = "buying@copper.example"
    first_order_number: int = 1001
    box_grams: int = 150
    low_stock_display: int = 10


def load_config(folder):
    """Read shop.json. Every setting is optional."""
    path = Path(folder) / "shop.json"
    if not path.exists():
        return Config()
    values = json.loads(path.read_text(encoding="utf-8"))
    unknown = set(values) - set(Config.__dataclass_fields__)
    if unknown:
        raise StockroomError(f"shop.json: unknown setting {', '.join(sorted(unknown))}")
    return Config(**values)
