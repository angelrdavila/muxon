import unittest

from minitpl import Environment, TemplateError


def render(source, **values):
    return Environment({"main": source}).render("main", **values)


class HiddenLoops(unittest.TestCase):
    def check(self, source, want, **values):
        with self.subTest(source):
            self.assertEqual(render(source, **values), want)

    def test_loop_object(self):
        self.check(
            "{% for x in xs %}{{ loop.index0 }}{{ loop.index }}{{ loop.first }}{{ loop.last }}{{ loop.length }} {% endfor %}",
            "01TrueFalse2 12FalseTrue2 ",
            xs="ab",
        )
        self.check("{% for x in xs %}{{ loop.index }}/{{ loop.length }} {% endfor %}", "1/3 2/3 3/3 ", xs=(n for n in range(3)))

    def test_nested_loops(self):
        self.check(
            "{% for a in xs %}{% for b in xs %}{{ loop.parent.index }}{{ loop.index }} {% endfor %}{{ loop.index }}{{ loop.last }};{% endfor %}",
            "11 12 1False;21 22 2True;",
            xs="ab",
        )
        self.check("{% for a in xs %}{{ loop.parent }}|{{ loop.parent == none }}{% endfor %}", "|True", xs="a")

    def test_unpacking(self):
        self.check("{% for a , b,c in xs %}{{ a }}{{ b }}{{ c }};{% endfor %}", "123;456;", xs=[(1, 2, 3), [4, 5, 6]])
        self.check("{% for pair in xs %}{{ pair[1] }}{% endfor %}", "2", xs=[(1, 2)])
        for item in [(1,), (1, 2, 3), 5]:
            with self.subTest(item), self.assertRaises(TemplateError) as caught:
                render("\n{% for a, b in xs %}{{ a }}{% endfor %}", xs=[item])
            self.assertEqual(caught.exception.line, 2)
        for source in ["{% for a, in xs %}{% endfor %}", "{% for a b in xs %}{% endfor %}", "{% for a, not in xs %}{% endfor %}"]:
            with self.subTest(source), self.assertRaises(TemplateError):
                render(source, xs=[])

    def test_else(self):
        source = "{% for x in xs %}{% if x %}y{% else %}n{% endif %}{% else %}empty{% endfor %}"
        self.check(source, "yn", xs=[1, 0])
        self.check(source, "empty", xs=[])
        self.check(source, "empty")
        self.check(source, "empty", xs=(x for x in ()))
        self.check("{% for x in [] %}{% else %}{{ x }}{{ loop }}.{% endfor %}", "outer.", x="outer")

    def test_scope(self):
        self.check("{% for x in xs %}{{ x }}{% endfor %}{{ x }}{{ loop }}", "12outer", x="outer", xs=[1, 2])
        self.check("{% for x in xs %}{% endfor %}[{{ x }}{{ loop }}]", "[]", xs=[1, 2])
        self.check("{% for x in xs %}{% endfor %}{{ loop }}", "mine", xs=[1], loop="mine")
        self.check("{% set n = 0 %}{% for x in xs %}{% set n = n + x %}{% endfor %}{{ n }}", "6", xs=[1, 2, 3])
        self.check("{% for x in xs %}{% set last = x %}{% endfor %}{{ last }}", "3", xs=[1, 2, 3])
        self.check("{% for x in xs %}{% set x = x * 2 %}{{ x }}{% endfor %}{{ x }}", "24outer", x="outer", xs=[1, 2])
        self.check(
            "{% for a in xs %}{% for b in xs %}{% set a = a ~ b %}{% set t = a %}{% endfor %}{{ a }} {% endfor %}{{ t }}",
            "112 212 212",
            xs=[1, 2],
        )
        self.check("{% for x in x %}{{ x }}{% endfor %}{{ x | length }}", "122", x=[1, 2])

    def test_include_sees_the_loop(self):
        env = Environment({
            "main": '{% for x in xs %}{% include "part" %}{% endfor %}{{ x }}{{ seen }}',
            "part": "{{ loop.index }}{{ x }}{% set seen = x %}",
        })
        self.assertEqual(env.render("main", xs="ab"), "1a2bb")


class HiddenWhitespace(unittest.TestCase):
    def test_trimming(self):
        for source, want in {
            "a \n {{- 1 -}} \n b": "a1b",
            "a {{ 1 -}} b": "a 1b",
            "a {{- 1 }} b": "a1 b",
            "a \n{#- note -#}\t b": "ab",
            "a {%- if true -%} b {%- endif -%} c": "abc",
            "{{ ' x ' -}}   y": " x y",
            "x  {{- ' y ' }}": "x y ",
            "{{ -1 }}|{{ - 1 }}|{{- -1 }}|{{- 1 - 1 -}}": "-1|-1|-1|0",
            "{{ 2 -}} {{- 3 }}": "23",
            "a {%- set b = 1 -%} {{ b }}": "a1",
            " {%- raw %} {{ x }} {% endraw -%} ": " {{ x }} ",
            "a {% raw -%} \n {%- x -%} {%- endraw %} b": "a {%- x -%} b",
            "{% raw %} {%- endraw %}|": "|",
        }.items():
            with self.subTest(source):
                self.assertEqual(render(source), want)

    def test_error_lines_after_trimming(self):
        for source, line in {
            "a\n\n{{- 1 -}}\n\n\n{{ 'a' + 1 }}": 6,
            "{#- a\nb -#}\n\n{%- if x -%}\n": 4,
            "{% raw -%}\n\n{%- endraw -%}\n{% nope %}": 4,
            "{% for x in [1] -%}\n\n{{- x.y.z -}}\n{% endfor %}": 3,
        }.items():
            with self.subTest(source), self.assertRaises(TemplateError) as caught:
                render(source)
            self.assertEqual(caught.exception.line, line)
            self.assertTrue(str(caught.exception).startswith(f"main:{line}: "))


if __name__ == "__main__":
    unittest.main()
