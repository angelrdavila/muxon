import unittest

from add import add


class AddTest(unittest.TestCase):
    def test_add(self):
        cases = [
            ("positive", 2, 3, 5),
            ("negative", -2, 3, 1),
            ("both negative", -2, -3, -5),
            ("zero", 0, 0, 0),
            ("float", 2.5, 0.5, 3.0),
            ("large integers", 10**20, 1, 10**20 + 1),
        ]
        for name, a, b, expected in cases:
            with self.subTest(name=name):
                self.assertEqual(add(a, b), expected)


if __name__ == "__main__":
    unittest.main()
