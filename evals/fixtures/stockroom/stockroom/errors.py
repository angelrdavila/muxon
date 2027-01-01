class StockroomError(Exception):
    """A request that the shop can't accept. The message is for the user."""


class UnknownProduct(StockroomError):
    def __init__(self, sku):
        super().__init__(f"there is no product {sku}")
        self.sku = sku


class UnknownOrder(StockroomError):
    def __init__(self, number):
        super().__init__(f"there is no order {number}")
        self.number = number


class OutOfStock(StockroomError):
    def __init__(self, sku, wanted, available):
        super().__init__(f"{sku}: {wanted} wanted, {available} available")
        self.sku = sku
        self.wanted = wanted
        self.available = available


class BrokenLog(StockroomError):
    """The event log can't be read."""
