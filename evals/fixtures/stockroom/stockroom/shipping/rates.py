from stockroom.errors import StockroomError

# Up to this many grams, cents to (home, abroad).
RATES = (
    (1_000, 490, 990),
    (5_000, 690, 1_690),
    (10_000, 1_050, 2_490),
    (31_500, 1_990, 4_990),
)


def rate(grams, country, home="DE"):
    """What a parcel costs in cents."""
    if grams <= 0:
        return 0
    for limit, at_home, abroad in RATES:
        if grams <= limit:
            return at_home if country.upper() == home else abroad
    raise StockroomError(f"{grams} g is too heavy for one parcel")
