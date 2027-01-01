from stockroom.errors import OutOfStock, StockroomError, UnknownOrder
from stockroom.inventory.availability import StockLevel
from tests.support import ShopCase


class OrderTest(ShopCase):
    def test_from_order_to_return(self):
        app = self.small_shop()
        number = app.place_order("Ida", {"SET": 2, "MUG": 1})
        self.assertEqual(app.stock("MUG"), StockLevel(30, 5, 25))
        app.ship(number, {"SET": 1})
        self.assertEqual(app.stock("MUG"), StockLevel(28, 3, 25))
        self.assertEqual(app.order(number)["status"], "open")
        app.cancel(number)
        self.assertEqual(app.stock("MUG"), StockLevel(28, 0, 28))
        self.assertEqual(app.order(number)["status"], "cancelled")
        app.take_back(number, {"SET": 1})
        self.assertEqual(app.stock("MUG"), StockLevel(30, 0, 30))
        self.assertEqual(app.stock("KET"), StockLevel(10, 0, 10))

    def test_damaged_returns_stay_out_of_stock(self):
        app = self.small_shop()
        number = app.place_order("Ida", {"KET": 2})
        app.ship(number)
        app.take_back(number, {"KET": 1}, damaged=True)
        self.assertEqual(app.stock("KET"), StockLevel(8, 0, 8))

    def test_price_stays(self):
        app = self.small_shop()
        number = app.place_order("Ida", {"KET": 2})
        app.change_price("KET", 9900)
        self.assertEqual(app.order(number)["total"], 17800)

    def test_refused(self):
        app = self.small_shop()
        with self.assertRaisesRegex(OutOfStock, "KET: 11 wanted, 10 available"):
            app.place_order("Ida", {"SET": 8, "KET": 3})
        number = app.place_order("Ida", {"KET": 2})
        for call in [
            lambda: app.place_order("Ida", {"KET": 0}),
            lambda: app.place_order("Ida", {}),
            lambda: app.ship(number, {"KET": 3}),
            lambda: app.ship(number, {"MUG": 1}),
            lambda: app.take_back(number, {"KET": 1}),
        ]:
            with self.assertRaises(StockroomError):
                call()
        app.ship(number)
        for call in [lambda: app.cancel(number), lambda: app.ship(number)]:
            with self.assertRaises(StockroomError):
                call()
        with self.assertRaises(UnknownOrder):
            app.order("7")

    def test_parcels(self):
        app = self.small_shop()
        number = app.place_order("Ida", {"SET": 2, "TEA": 1})
        self.assertEqual(app.pick_list(number), {"KET": 2, "MUG": 4, "TEA": 1})
        self.assertEqual(app.parcel_grams(number), 2 * 1150 + 4 * 340 + 120 + 150)
        self.assertEqual(app.shipping_rate(number, "de"), 690)
        self.assertEqual(app.shipping_rate(number, "FR"), 1690)
        self.assertIn("3.93 kg", app.parcel_label(number))
        app.ship(number)
        self.assertEqual(app.pick_list(number), {})
        self.assertEqual(app.parcel_grams(number), 0)
