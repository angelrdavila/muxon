from stockroom.errors import StockroomError, UnknownProduct
from tests.support import ShopCase


class CatalogTest(ShopCase):
    def test_skus_ignore_case(self):
        app = self.small_shop()
        self.assertEqual(app.page(" ket ")["sku"], "KET")
        with self.assertRaisesRegex(StockroomError, "KET exists already"):
            app.add_product("ket", "Again", 1)
        with self.assertRaises(UnknownProduct):
            app.page("NOPE")

    def test_bundles(self):
        app = self.small_shop()
        self.assertEqual(app.page("SET")["contents"], ["1 x Kettle", "2 x Mug"])
        app.set_bundle("BIG", "Big Set", 20000, {"set": 2, "TEA": 1})
        self.assertEqual(app.page("BIG")["available"], 5)
        for sku, contents in {"SET": {"BIG": 1}, "BIG": {"BIG": 1}, "KET": {"MUG": 1}, "NEW": {}}.items():
            with self.subTest(sku), self.assertRaises(StockroomError):
                app.set_bundle(sku, "Wrong", 1, contents)

    def test_import(self):
        app = self.small_shop()
        path = self.folder / "new.csv"
        path.write_text("sku,name,price,grams\njug,Jug,12.50,800\nPOT,Pot,30,\n", encoding="utf-8")
        self.assertEqual(app.import_products(path), 2)
        self.assertEqual(app.page("JUG")["price"], "12.50")
        path.write_text("sku,name,price\nPAN,Pan,10\nLID,Lid,1.5\n", encoding="utf-8")
        with self.assertRaisesRegex(StockroomError, "row 3: not an amount"):
            app.import_products(path)
        self.assertEqual(app.search("pan"), [])

    def test_search(self):
        app = self.small_shop()
        app.add_product("CAF", "Café Kettle", 100)
        self.assertEqual([page["sku"] for page in app.search("KETTLE")], ["KET", "CAF"])
        self.assertEqual([page["sku"] for page in app.search("kettle cafe")], ["CAF"])
        self.assertEqual(app.search(" "), [])
