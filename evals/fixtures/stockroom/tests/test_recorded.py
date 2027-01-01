from tests.support import ShopCase


class RecordedShopTest(ShopCase):
    def test_kettles_on_friday(self):
        """The log of our shop, up to the cancellation on Friday the 13th."""
        app = self.open("friday.jsonl")
        self.assertEqual(app.page("KET-CU")["available"], 1)
