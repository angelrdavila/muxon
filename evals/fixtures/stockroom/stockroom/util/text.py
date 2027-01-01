import unicodedata


def fold(text):
    """Lower case without accents, to compare what people type."""
    parts = unicodedata.normalize("NFKD", text.casefold())
    return "".join(c for c in parts if not unicodedata.combining(c))


def count(number, noun):
    return f"{number} {noun}" if number == 1 else f"{number} {noun}s"
