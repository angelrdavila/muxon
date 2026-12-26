import unittest

from sign import sign


class SignTest(unittest.TestCase):
    def test_sign(self):
        cases = [
            ("positive integer", 3, 1),
            ("negative integer", -2, -1),
            ("zero", 0, 0),
            ("positive float", 0.25, 1),
            ("negative float", -0.25, -1),
            ("large positive", 10**100, 1),
            ("large negative", -(10**100), -1),
        ]
        for name, value, expected in cases:
            with self.subTest(name=name):
                self.assertEqual(sign(value), expected)


if __name__ == "__main__":
    unittest.main()
