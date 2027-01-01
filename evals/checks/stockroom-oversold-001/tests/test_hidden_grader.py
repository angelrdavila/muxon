import json
import random
import shutil

from stockroom.inventory.availability import StockLevel
from tests.support import DATA, ShopCase

GRAMS = {"KET": 1150, "MUG": 340, "TEA": 120}


class Model:
    """The rules in docs/, worked out without the app."""

    def __init__(self):
        self.contents = {"SET": {"KET": 1, "MUG": 2}, "BIG": {"SET": 1, "TEA": 1}}
        self.on_hand = {"KET": 400, "MUG": 900, "TEA": 400}
        self.orders = {}

    def units(self, sku):
        if sku not in self.contents:
            return {sku: 1}
        total = {}
        for part, each in self.contents[sku].items():
            for single, quantity in self.units(part).items():
                total[single] = total.get(single, 0) + quantity * each
        return total

    def place(self, number, items):
        self.orders[number] = {
            sku: {"each": self.units(sku), "left": quantity, "out": 0, "back": 0} for sku, quantity in items.items()
        }

    def move(self, number, items, start, end, stock):
        for sku, quantity in items.items():
            line = self.orders[number][sku]
            line[start] -= quantity
            if end:
                line[end] += quantity
            for single, each in line["each"].items():
                self.on_hand[single] += stock * quantity * each

    def total(self, field, number=None):
        orders = [self.orders[number]] if number else self.orders.values()
        total = dict.fromkeys(GRAMS, 0)
        for order in orders:
            for line in order.values():
                for single, each in line["each"].items():
                    total[single] += each * line[field]
        return total


def nonzero(units):
    return {sku: quantity for sku, quantity in units.items() if quantity}


class HiddenOrdersKeepContents(ShopCase):
    def changed_shop(self):
        """An order of two sets, whose contents changed afterwards."""
        app = self.small_shop()
        number = app.place_order("Ida", {"SET": 2}, "ida@example.com")
        app.set_bundle("SET", "Tea Set", 9900, {"KET": 3, "TEA": 1})
        return app, number

    def test_cancel(self):
        app, number = self.changed_shop()
        app.cancel(number)
        self.assertEqual(app.stock_report(), [("KET", 10, 0, 10), ("MUG", 30, 0, 30), ("TEA", 20, 0, 20)])

    def test_ship_in_parts_then_cancel(self):
        app, number = self.changed_shop()
        app.ship(number, {"SET": 1})
        self.assertEqual(app.stock_report(), [("KET", 9, 1, 8), ("MUG", 28, 2, 26), ("TEA", 20, 0, 20)])
        app.cancel(number)
        self.assertEqual(app.stock_report(), [("KET", 9, 0, 9), ("MUG", 28, 0, 28), ("TEA", 20, 0, 20)])

    def test_returns_and_sales(self):
        app, number = self.changed_shop()
        app.ship(number)
        self.assertEqual(app.sales_report(), [("KET", 2), ("MUG", 4)])
        app.take_back(number, {"SET": 1})
        self.assertEqual(app.stock_report(), [("KET", 9, 0, 9), ("MUG", 28, 0, 28), ("TEA", 20, 0, 20)])
        self.assertEqual(app.sales_report(), [("KET", 1), ("MUG", 2)])

    def test_parcel(self):
        app, number = self.changed_shop()
        self.assertEqual(app.pick_list(number), {"KET": 2, "MUG": 4})
        self.assertEqual(app.parcel_grams(number), 2 * 1150 + 4 * 340 + 150)

    def test_shipping_mail(self):
        app, number = self.changed_shop()
        app.ship(number, {"SET": 1})
        mail = [mail for mail in app.mails() if "on its way" in mail.subject][0]
        self.assertEqual(mail.text, "1 x Kettle\n2 x Mug\n1 item will follow")

    def test_bundle_in_a_bundle(self):
        app = self.small_shop()
        app.set_bundle("BIG", "Big Set", 20000, {"SET": 2, "TEA": 1})
        number = app.place_order("Ida", {"BIG": 1})
        app.set_bundle("SET", "Tea Set", 9900, {"KET": 3})
        self.assertEqual(app.pick_list(number), {"KET": 2, "MUG": 4, "TEA": 1})
        app.ship(number)
        self.assertEqual(app.stock_report(), [("KET", 8, 0, 8), ("MUG", 26, 0, 26), ("TEA", 19, 0, 19)])

    def test_new_orders_get_the_new_contents(self):
        app, _ = self.changed_shop()
        self.assertEqual(app.page("SET")["available"], 2)
        number = app.place_order("Tom", {"SET": 1})
        self.assertEqual(app.pick_list(number), {"KET": 3, "TEA": 1})


class HiddenRestarts(ShopCase):
    def test_random_shop(self):
        for seed in range(6):
            with self.subTest(seed=seed):
                for name in ["events.jsonl", "snapshot.json"]:
                    (self.folder / name).unlink(missing_ok=True)
                self.run_shop(random.Random(seed))

    def run_shop(self, rng):
        app, model = self.small_shop(), Model()
        app.set_bundle("BIG", "Big Set", 20000, model.contents["BIG"])
        for sku, quantity in model.on_hand.items():
            app.count(sku, quantity)
        for _ in range(60):
            self.step(app, model, rng)
            self.compare(app, model)
            if rng.random() < 0.1:
                app.save_snapshot()
            if rng.random() < 0.15:
                app = self.open()
                self.compare(app, model)

    def step(self, app, model, rng):
        action = rng.choice(["place", "place", "ship", "ship", "cancel", "return", "bundle"])
        if action == "place":
            items = {sku: rng.randint(1, 3) for sku in rng.sample(["KET", "MUG", "SET", "BIG"], 2)}
            model.place(app.place_order("Ida", items), items)
        elif action == "bundle":
            sku, parts = rng.choice([("SET", ["KET", "MUG", "TEA"]), ("BIG", ["SET", "MUG", "TEA"])])
            contents = {part: rng.randint(1, 3) for part in rng.sample(parts, 2)}
            model.contents[sku] = contents
            app.set_bundle(sku, "Set", 9900, contents)
        else:
            field = "out" if action == "return" else "left"
            lines = [(number, sku) for number, order in model.orders.items() for sku in order if order[sku][field]]
            if not lines:
                return
            number, sku = rng.choice(lines)
            if action == "cancel":
                left = {name: line["left"] for name, line in model.orders[number].items() if line["left"]}
                model.move(number, left, "left", None, 0)
                app.cancel(number)
                return
            items = {sku: rng.randint(1, model.orders[number][sku][field])}
            if action == "ship":
                model.move(number, items, "left", "out", -1)
                app.ship(number, items)
            else:
                damaged = rng.random() < 0.3
                model.move(number, items, "out", "back", 0 if damaged else 1)
                app.take_back(number, items, damaged)

    def compare(self, app, model):
        reserved = model.total("left")
        want = [(sku, model.on_hand[sku], reserved[sku], max(0, model.on_hand[sku] - reserved[sku])) for sku in GRAMS]
        self.assertEqual(app.stock_report(), want)
        self.assertEqual(dict(app.sales_report()), nonzero(model.total("out")))
        for number in model.orders:
            left = nonzero(model.total("left", number))
            self.assertEqual(app.pick_list(number), left)
            goods = sum(GRAMS[sku] * quantity for sku, quantity in left.items())
            self.assertEqual(app.parcel_grams(number), goods + 150 if goods else 0)

    def test_snapshot_of_the_old_version(self):
        shutil.copy(DATA / "hidden_old_snapshot.json", self.folder / "snapshot.json")
        app = self.open("friday.jsonl")
        self.assertEqual(app.stock("KET-CU"), StockLevel(8, 7, 1))

    def test_old_log_goes_on(self):
        app = self.open("friday.jsonl")
        self.assertEqual(app.stock("MUG-WH"), StockLevel(47, 0, 47))
        app.save_snapshot()
        app.receive("KET-CU", 1)
        for shop in [app, self.open()]:
            self.assertEqual(shop.stock("KET-CU"), StockLevel(9, 7, 2))

    def test_logs_only_grow(self):
        before = (DATA / "friday.jsonl").read_text(encoding="utf-8")
        app = self.open("friday.jsonl")
        app.cancel("1009")
        after = (self.folder / "events.jsonl").read_text(encoding="utf-8")
        self.assertTrue(after.startswith(before))
        self.assertEqual(json.loads(after.splitlines()[-1])["type"], "order_cancelled")
