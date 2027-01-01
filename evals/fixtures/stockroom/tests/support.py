import shutil
import tempfile
import unittest
from pathlib import Path

from stockroom.app import App
from stockroom.clock import FixedClock

DATA = Path(__file__).parent / "data"


class ShopCase(unittest.TestCase):
    """A test with its own shop folder."""

    def setUp(self):
        self.folder = Path(tempfile.mkdtemp(prefix="stockroom-"))
        self.addCleanup(shutil.rmtree, self.folder, ignore_errors=True)
        self.clock = FixedClock()

    def open(self, log=None):
        """Start the app, on a copy of a recorded log if one is named."""
        if log:
            shutil.copy(DATA / log, self.folder / "events.jsonl")
        return App(self.folder, self.clock)

    def small_shop(self):
        app = self.open()
        app.add_product("KET", "Kettle", 8900, grams=1150, category="kettles")
        app.add_product("MUG", "Mug", 900, grams=340, category="mugs", reorder_level=4)
        app.add_product("TEA", "Tea", 650, grams=120)
        app.set_bundle("SET", "Tea Set", 9900, {"KET": 1, "MUG": 2})
        app.receive("KET", 10)
        app.receive("MUG", 30)
        app.receive("TEA", 20)
        return app
