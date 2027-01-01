import io
import json

from stockroom.cli import main
from stockroom.errors import BrokenLog
from tests.support import ShopCase


class ShopTest(ShopCase):
    def test_pages(self):
        app = self.small_shop()
        self.assertEqual(app.page("MUG")["stock"], "in stock")
        self.assertEqual(app.page("KET")["stock"], "only 10 left")
        number = app.place_order("Ida", {"KET": 10})
        self.assertEqual(app.page("KET")["stock"], "sold out")
        self.assertEqual(app.page("SET")["stock"], "sold out")
        app.cancel(number)
        self.assertEqual(app.page("KET")["stock"], "only 10 left")

    def test_mails(self):
        app = self.small_shop()
        number = app.place_order("Ida", {"SET": 1, "MUG": 24}, "ida@example.com")
        app.ship(number, {"SET": 1})
        placed, low, shipped = app.mails()[-3:]
        self.assertIn("1 x Tea Set, 99.00", placed.text)
        self.assertEqual((low.to, low.text), ("buying@copper.example", "MUG Mug: 4 available, level 4"))
        self.assertEqual(shipped.text, "1 x Kettle\n2 x Mug\n24 items will follow")

    def test_reports(self):
        app = self.small_shop()
        number = app.place_order("Ida", {"SET": 3})
        app.ship(number, {"SET": 2})
        app.take_back(number, {"SET": 1})
        self.assertEqual(app.stock_report(), [("KET", 9, 1, 8), ("MUG", 28, 2, 26), ("TEA", 20, 0, 20)])
        self.assertEqual(app.sales_report(), [("KET", 1), ("MUG", 2)])

    def test_restart(self):
        app = self.small_shop()
        first = app.place_order("Ida", {"SET": 3}, "ida@example.com")
        app.save_snapshot()
        app.ship(first, {"SET": 1})
        for name in ["with a snapshot", "from the log"]:
            with self.subTest(name):
                again = self.open()
                self.assertEqual(again.stock_report(), app.stock_report())
                self.assertEqual(again.order(first), app.order(first))
                self.assertEqual(again.mails(), [])
            (self.folder / "snapshot.json").unlink()
            app.save_snapshot()
            content = json.loads((self.folder / "snapshot.json").read_text(encoding="utf-8"))
            content["version"] = 1
            (self.folder / "snapshot.json").write_text(json.dumps(content), encoding="utf-8")

    def test_broken_log(self):
        (self.folder / "events.jsonl").write_text('{"seq": 1}\n', encoding="utf-8")
        with self.assertRaisesRegex(BrokenLog, "events.jsonl:1: not an event"):
            self.open()

    def test_command_line(self):
        self.small_shop()
        out = io.StringIO()
        self.assertEqual(main([str(self.folder), "stock"], out), 0)
        self.assertEqual(out.getvalue().splitlines()[1], "KET       10         0         10")
