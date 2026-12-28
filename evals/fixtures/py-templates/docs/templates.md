# minitpl templates

`Environment(templates).render(name, **values)` renders a template from a dict of sources. `minitpl.py` has the whole engine: lexer, parser, nodes and environment.

## Tags

| Syntax | Meaning |
|--------|---------|
| `{{ expression }}` | Print a value. `None` and missing names print nothing. |
| `{% if a %}..{% elif b %}..{% else %}..{% endif %}` | Choose a branch. |
| `{% for x in items %}..{% else %}..{% endfor %}` | Repeat. The `else` part renders when there was nothing to loop over. |
| `{% set name = expression %}` | Set a variable. |
| `{% include "name" %}` | Render another template. It sees the current variables. |
| `{% raw %}..{% endraw %}` | Print the content as it is, tags included. |
| `{# comment #}` | Print nothing. |

## Loops

- `{% for a, b in pairs %}` unpacks each item. The number of names must match the length of the item, or rendering fails.
- Inside the body, `loop` describes the innermost loop: `loop.index` (from 1), `loop.index0`, `loop.first`, `loop.last` and `loop.length`. `loop.parent` is the `loop` of the loop around it, or `None`.
- `loop` works for any iterable, including generators.
- The loop variables and `loop` belong to the loop. After it ends, names that they covered have their earlier values again, and the others are gone. The `else` part doesn't see them.
- `{% set %}` inside a loop changes the variable around the loop, so totals and flags can be carried out of it. A new name is created outside all loops. Setting a loop variable changes it for the current round only.

## Whitespace control

A `-` next to a delimiter removes all whitespace, including newlines, between the tag and the next text or tag on that side: `{%- if a -%}`, `{{- a -}}`, `{#- note -#}`.

- It only affects template text, never printed values.
- It works on `raw` and `endraw` as well: `{% raw -%}` trims the start of the raw content and `{%- endraw %}` trims its end. Apart from that, raw content never changes, even when it contains `{%-`.
- `{{ -1 }}` and `{{ - 1 }}` print a negative number. Only a `-` directly after the delimiter is whitespace control.

## Errors

Every failure is a `TemplateError` with `template` (the name) and `line` (from 1) of the tag that failed, however much whitespace was trimmed before it. The message starts with `name:line: `.
