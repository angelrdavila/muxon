"""A small text template engine. See docs/templates.md."""

import re

_TAG = re.compile(r"\{\{(.*?)\}\}|\{%(.*?)%\}|\{#(.*?)#\}", re.S)
_ENDRAW = re.compile(r"\{%\s*endraw\s*%\}")
_TOKEN = re.compile(
    r"""\s*(?:
        (?P<number>\d+(?:\.\d+)?)
      | (?P<string>"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*')
      | (?P<name>[A-Za-z_]\w*)
      | (?P<op>==|!=|<=|>=|[-+*/%<>()\[\].,|~=:])
    )""",
    re.X,
)
_KEYWORDS = {"and", "or", "not", "in", "true", "false", "none"}
_NAME = re.compile(r"[A-Za-z_]\w*\Z")


class TemplateError(Exception):
    """A template that can't be parsed or rendered."""

    def __init__(self, message, template, line):
        super().__init__(f"{template}:{line}: {message}")
        self.template = template
        self.line = line


class Undefined:
    """The value of a name that isn't set. It is false and prints nothing."""

    def __init__(self, name):
        self.name = name

    def __bool__(self):
        return False

    def __str__(self):
        return ""

    def __iter__(self):
        return iter(())

    def __eq__(self, other):
        return other is None or isinstance(other, Undefined)

    __hash__ = None


# Expressions


class Literal:
    def __init__(self, value):
        self.value = value

    def eval(self, ctx):
        return self.value


class Name:
    def __init__(self, name):
        self.name = name

    def eval(self, ctx):
        return ctx.get(self.name)


class ListExpr:
    def __init__(self, items):
        self.items = items

    def eval(self, ctx):
        return [item.eval(ctx) for item in self.items]


class Lookup:
    """target.name or target[key]"""

    def __init__(self, target, key):
        self.target = target
        self.key = key

    def eval(self, ctx):
        target = self.target.eval(ctx)
        key = self.key.eval(ctx)
        if isinstance(target, Undefined):
            raise ValueError(f"{target.name!r} is not defined")
        try:
            return target[key]
        except (KeyError, IndexError, TypeError):
            pass
        if isinstance(key, str) and not key.startswith("_"):
            return getattr(target, key, Undefined(key))
        return Undefined(str(key))


class Unary:
    def __init__(self, op, operand):
        self.op = op
        self.operand = operand

    def eval(self, ctx):
        value = self.operand.eval(ctx)
        return not value if self.op == "not" else -value


class Binary:
    OPS = {
        "+": lambda a, b: a + b,
        "-": lambda a, b: a - b,
        "*": lambda a, b: a * b,
        "/": lambda a, b: a / b,
        "%": lambda a, b: a % b,
        "~": lambda a, b: to_text(a) + to_text(b),
        "==": lambda a, b: a == b,
        "!=": lambda a, b: a != b,
        "<": lambda a, b: a < b,
        "<=": lambda a, b: a <= b,
        ">": lambda a, b: a > b,
        ">=": lambda a, b: a >= b,
        "in": lambda a, b: a in b,
    }

    def __init__(self, op, left, right):
        self.op = op
        self.left = left
        self.right = right

    def eval(self, ctx):
        if self.op == "and":
            return self.left.eval(ctx) and self.right.eval(ctx)
        if self.op == "or":
            return self.left.eval(ctx) or self.right.eval(ctx)
        return self.OPS[self.op](self.left.eval(ctx), self.right.eval(ctx))


class Filter:
    def __init__(self, target, name, args):
        self.target = target
        self.name = name
        self.args = args

    def eval(self, ctx):
        function = ctx.env.filters.get(self.name)
        if function is None:
            raise ValueError(f"unknown filter {self.name!r}")
        return function(self.target.eval(ctx), *(arg.eval(ctx) for arg in self.args))


class ExpressionParser:
    """Parses one expression. Lowest precedence first: or, and, not,
    comparison, + - ~, * / %, unary minus, then lookups and filters."""

    def __init__(self, source):
        self.tokens = self._tokenize(source)
        self.pos = 0

    @staticmethod
    def _tokenize(source):
        tokens = []
        pos = 0
        end = len(source.rstrip())
        while pos < end:
            match = _TOKEN.match(source, pos)
            if match is None:
                raise ValueError(f"unexpected {source[pos:].strip()[0]!r}")
            kind = match.lastgroup
            text = match.group(kind)
            if kind == "name" and text in _KEYWORDS:
                kind = "keyword"
            tokens.append((kind, text))
            pos = match.end()
        tokens.append(("end", ""))
        return tokens

    def peek(self):
        return self.tokens[self.pos]

    def next(self):
        token = self.tokens[self.pos]
        self.pos += 1
        return token

    def accept(self, *texts):
        kind, text = self.peek()
        if kind in ("op", "keyword") and text in texts:
            self.pos += 1
            return text
        return None

    def expect(self, text):
        if not self.accept(text):
            raise ValueError(f"expected {text!r}, found {self.peek()[1] or 'the end'!r}")

    def parse(self):
        node = self.parse_or()
        if self.peek()[0] != "end":
            raise ValueError(f"unexpected {self.peek()[1]!r}")
        return node

    def parse_or(self):
        node = self.parse_and()
        while self.accept("or"):
            node = Binary("or", node, self.parse_and())
        return node

    def parse_and(self):
        node = self.parse_not()
        while self.accept("and"):
            node = Binary("and", node, self.parse_not())
        return node

    def parse_not(self):
        if self.accept("not"):
            return Unary("not", self.parse_not())
        return self.parse_comparison()

    def parse_comparison(self):
        node = self.parse_sum()
        op = self.accept("==", "!=", "<=", ">=", "<", ">", "in")
        if op:
            return Binary(op, node, self.parse_sum())
        return node

    def parse_sum(self):
        node = self.parse_product()
        while op := self.accept("+", "-", "~"):
            node = Binary(op, node, self.parse_product())
        return node

    def parse_product(self):
        node = self.parse_unary()
        while op := self.accept("*", "/", "%"):
            node = Binary(op, node, self.parse_unary())
        return node

    def parse_unary(self):
        if self.accept("-"):
            return Unary("-", self.parse_unary())
        return self.parse_postfix()

    def parse_postfix(self):
        node = self.parse_atom()
        while True:
            if self.accept("."):
                kind, text = self.next()
                if kind not in ("name", "keyword"):
                    raise ValueError("expected a name after '.'")
                node = Lookup(node, Literal(text))
            elif self.accept("["):
                node = Lookup(node, self.parse_or())
                self.expect("]")
            elif self.accept("|"):
                kind, text = self.next()
                if kind != "name":
                    raise ValueError("expected a filter name after '|'")
                node = Filter(node, text, self.parse_args())
            else:
                return node

    def parse_args(self):
        args = []
        if self.accept("("):
            while not self.accept(")"):
                if args:
                    self.expect(",")
                args.append(self.parse_or())
        return args

    def parse_atom(self):
        kind, text = self.next()
        if kind == "number":
            return Literal(float(text) if "." in text else int(text))
        if kind == "string":
            return Literal(re.sub(r"\\(.)", self._unescape, text[1:-1]))
        if kind == "name":
            return Name(text)
        if kind == "keyword" and text in ("true", "false", "none"):
            return Literal({"true": True, "false": False, "none": None}[text])
        if text == "(":
            node = self.parse_or()
            self.expect(")")
            return node
        if text == "[":
            items = []
            while not self.accept("]"):
                if items:
                    self.expect(",")
                items.append(self.parse_or())
            return ListExpr(items)
        raise ValueError(f"unexpected {text or 'end of expression'!r}")

    @staticmethod
    def _unescape(match):
        return {"n": "\n", "t": "\t"}.get(match.group(1), match.group(1))


# Template nodes


class Text:
    def __init__(self, text):
        self.text = text

    def render(self, ctx, out):
        out.append(self.text)


class Output:
    def __init__(self, expression, line):
        self.expression = expression
        self.line = line

    def render(self, ctx, out):
        with ctx.errors(self.line):
            out.append(to_text(self.expression.eval(ctx)))


class If:
    def __init__(self, branches, otherwise):
        self.branches = branches
        self.otherwise = otherwise

    def render(self, ctx, out):
        for test, line, body in self.branches:
            with ctx.errors(line):
                chosen = bool(test.eval(ctx))
            if chosen:
                render_all(body, ctx, out)
                return
        render_all(self.otherwise, ctx, out)


class For:
    def __init__(self, name, iterable, body, line):
        self.name = name
        self.iterable = iterable
        self.body = body
        self.line = line

    def render(self, ctx, out):
        with ctx.errors(self.line):
            items = iter(self.iterable.eval(ctx) or ())
        for item in items:
            ctx.set(self.name, item)
            render_all(self.body, ctx, out)


class Set:
    def __init__(self, name, expression, line):
        self.name = name
        self.expression = expression
        self.line = line

    def render(self, ctx, out):
        with ctx.errors(self.line):
            ctx.set(self.name, self.expression.eval(ctx))


class Include:
    def __init__(self, expression, line):
        self.expression = expression
        self.line = line

    def render(self, ctx, out):
        with ctx.errors(self.line):
            name = self.expression.eval(ctx)
            nodes = ctx.env.nodes(name)
            if name in ctx.stack:
                raise ValueError(f"{name!r} includes itself")
        ctx.stack.append(name)
        render_all(nodes, ctx, out)
        ctx.stack.pop()


def render_all(nodes, ctx, out):
    for node in nodes:
        node.render(ctx, out)


def to_text(value):
    return "" if value is None else str(value)


# Lexing and parsing


class Lexer:
    """Splits a template into (kind, value, line) tokens. The kinds are text,
    output and block."""

    def __init__(self, source, name):
        self.source = source
        self.name = name

    def tokens(self):
        pos = 0
        while True:
            match = _TAG.search(self.source, pos)
            if match is None:
                yield "text", self.source[pos:], self.line_at(pos)
                return
            line = self.line_at(match.start())
            yield "text", self.source[pos:match.start()], self.line_at(pos)
            pos = match.end()
            output, block, _ = match.groups()
            if output is not None:
                yield "output", output.strip(), line
            elif block is not None and block.strip() == "raw":
                end = _ENDRAW.search(self.source, pos)
                if end is None:
                    raise TemplateError("raw is never closed", self.name, line)
                yield "text", self.source[pos:end.start()], line
                pos = end.end()
            elif block is not None:
                yield "block", block.strip(), line

    def line_at(self, pos):
        return self.source.count("\n", 0, pos) + 1


class Parser:
    def __init__(self, source, name):
        self.name = name
        self.tokens = list(Lexer(source, name).tokens())
        self.pos = 0

    def parse(self):
        nodes, end, line = self.parse_until(())
        if end is not None:
            raise TemplateError(f"unexpected {end[0]!r}", self.name, line)
        return nodes

    def parse_until(self, ends):
        """Parses nodes up to a block whose first word is in ends. Returns the
        nodes, that block as (word, rest) and its line."""
        nodes = []
        while self.pos < len(self.tokens):
            kind, value, line = self.tokens[self.pos]
            self.pos += 1
            if kind == "text":
                if value:
                    nodes.append(Text(value))
                continue
            if kind == "output":
                nodes.append(Output(self.expression(value, line), line))
                continue
            word, _, rest = value.partition(" ")
            rest = rest.strip()
            if word in ends:
                return nodes, (word, rest), line
            handler = getattr(self, "parse_" + word + "_block", None)
            if handler is None:
                raise TemplateError(f"unexpected {word!r}", self.name, line)
            nodes.append(handler(rest, line))
        return nodes, None, None

    def expression(self, source, line):
        try:
            return ExpressionParser(source).parse()
        except ValueError as error:
            raise TemplateError(str(error), self.name, line) from None

    def parse_if_block(self, rest, line):
        branches = []
        test, test_line = self.expression(rest, line), line
        while True:
            body, end, end_line = self.parse_until(("elif", "else", "endif"))
            if end is None:
                raise TemplateError("if is never closed", self.name, line)
            branches.append((test, test_line, body))
            if end[0] == "elif":
                test, test_line = self.expression(end[1], end_line), end_line
                continue
            otherwise = []
            if end[0] == "else":
                otherwise, end, _ = self.parse_until(("endif",))
                if end is None:
                    raise TemplateError("if is never closed", self.name, line)
            return If(branches, otherwise)

    def parse_for_block(self, rest, line):
        name, found, iterable = rest.partition(" in ")
        name = name.strip()
        if not found or not _NAME.match(name) or name in _KEYWORDS:
            raise TemplateError("expected: for name in expression", self.name, line)
        iterable = self.expression(iterable, line)
        body, end, _ = self.parse_until(("endfor",))
        if end is None:
            raise TemplateError("for is never closed", self.name, line)
        return For(name, iterable, body, line)

    def parse_set_block(self, rest, line):
        name, found, expression = rest.partition("=")
        name = name.strip()
        if not found or not _NAME.match(name) or name in _KEYWORDS:
            raise TemplateError("expected: set name = expression", self.name, line)
        return Set(name, self.expression(expression, line), line)

    def parse_include_block(self, rest, line):
        return Include(self.expression(rest, line), line)


# Rendering


class _Errors:
    """Turns errors from expressions into TemplateErrors with a position."""

    def __init__(self, template, line):
        self.template = template
        self.line = line

    def __enter__(self):
        return self

    def __exit__(self, kind, error, traceback):
        if isinstance(error, Exception) and not isinstance(error, TemplateError):
            raise TemplateError(str(error), self.template, self.line) from error
        return False


class Context:
    """The variables of one render, and the templates being rendered."""

    def __init__(self, env, name, values):
        self.env = env
        self.stack = [name]
        self.values = dict(values)

    def get(self, name):
        if name in self.values:
            return self.values[name]
        return Undefined(name)

    def set(self, name, value):
        self.values[name] = value

    def errors(self, line):
        return _Errors(self.stack[-1], line)


def _default(value, fallback=""):
    return fallback if value is None or isinstance(value, Undefined) else value


def _indent(value, width=4):
    return to_text(value).replace("\n", "\n" + " " * width)


DEFAULT_FILTERS = {
    "default": _default,
    "indent": _indent,
    "join": lambda value, separator="": separator.join(to_text(item) for item in value),
    "length": len,
    "lower": lambda value: to_text(value).lower(),
    "replace": lambda value, old, new: to_text(value).replace(old, new),
    "sort": sorted,
    "trim": lambda value: to_text(value).strip(),
    "upper": lambda value: to_text(value).upper(),
}


class Environment:
    """Renders templates from a dict of name to source."""

    def __init__(self, templates, filters=None):
        self.templates = dict(templates)
        self.filters = {**DEFAULT_FILTERS, **(filters or {})}
        self._parsed = {}

    def nodes(self, name):
        if name not in self._parsed:
            if name not in self.templates:
                raise ValueError(f"no template {name!r}")
            self._parsed[name] = Parser(self.templates[name], name).parse()
        return self._parsed[name]

    def render(self, name, **values):
        out = []
        render_all(self.nodes(name), Context(self, name, values), out)
        return "".join(out)
