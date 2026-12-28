import unittest

from minitpl import Environment, TemplateError


def render(source, **values):
    return Environment({"main": source}).render("main", **values)


class ExistingBehavior(unittest.TestCase):
    def test_expressions(self):
        for source, want in {
            "{{ 1 + 2 * 3 }}": "7",
            "{{ (1 + 2) * 3 - 1 }}": "8",
            "{{ user.name | upper }}": "ANN",
            "{{ user['tags'] | sort | join(', ') }}": "a, b",
            "{{ missing }}{{ none }}": "",
            "{{ missing | default('x') }}": "x",
            "{{ 'a' ~ 1 ~ \"\\n\" }}": "a1\n",
            "{{ not missing and 2 in [1, 2] }}": "True",
            "{{ - 1 }}": "-1",
        }.items():
            with self.subTest(source):
                self.assertEqual(render(source, user={"name": "Ann", "tags": ["b", "a"]}), want)

    def test_blocks(self):
        source = "{% if n > 1 %}many{% elif n == 1 %}one{% else %}none{% endif %}"
        self.assertEqual([render(source, n=n) for n in (0, 1, 2)], ["none", "one", "many"])
        self.assertEqual(render("{% for x in xs %}<{{ x }}>{% endfor %}", xs=[1, 2]), "<1><2>")
        self.assertEqual(render("{% set a = 2 %}{{ a * a }}"), "4")
        self.assertEqual(render("a{# {{ b }} #}c"), "ac")
        self.assertEqual(render("{% raw %}{{ a }} {%- b -%}{% endraw %}!"), "{{ a }} {%- b -%}!")

    def test_include(self):
        env = Environment({"main": 'a{% include "part" %}c', "part": "{{ b }}", "self": '{% include "self" %}'})
        self.assertEqual(env.render("main", b="b"), "abc")
        with self.assertRaisesRegex(TemplateError, "self:1: 'self' includes itself"):
            env.render("self")

    def test_errors_have_a_position(self):
        for source, line in {
            "a\n{{ 1 + }}": 2,
            "a\n\n{% if x %}": 3,
            "{% endif %}": 1,
            "\n{{ missing.name }}": 2,
            "\n{{ 'a' + 1 }}": 2,
            "{% for in x %}": 1,
        }.items():
            with self.subTest(source), self.assertRaises(TemplateError) as caught:
                render(source)
            self.assertEqual((caught.exception.template, caught.exception.line), ("main", line))


class NewLoopFeatures(unittest.TestCase):
    def test_table(self):
        source = """\
{% for name, price in items -%}
  {{ loop.index }}/{{ loop.length }} {{ name }}: {{ price }}
{%- if not loop.last %},
{% endif %}
{%- else -%}
  nothing
{%- endfor %}
"""
        self.assertEqual(render(source, items=[("tea", 3), ("jam", 5)]), "1/2 tea: 3,\n2/2 jam: 5\n")
        self.assertEqual(render(source, items=[]), "nothing\n")


if __name__ == "__main__":
    unittest.main()
