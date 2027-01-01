from stockroom.util.text import fold


def search(catalog, text):
    """Products that have every word of text in their SKU, name or category.

    Products whose name starts with the text come first.
    """
    words = fold(text).split()
    if not words:
        return []
    found = []
    for product in catalog.all():
        haystack = fold(f"{product.sku} {product.name} {product.category}")
        if all(word in haystack for word in words):
            found.append(product)
    start = " ".join(words)
    return sorted(found, key=lambda product: (not fold(product.name).startswith(start), fold(product.name), product.sku))
