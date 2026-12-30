package preview

import (
	"encoding/binary"
	"strings"
	"testing"
	"unicode/utf16"
)

func TestWithScript(t *testing.T) {
	for name, page := range map[string]string{
		"whole page":         "<!DOCTYPE html>\n<html lang=\"en\">\n<head>\n|<title>a</title></head><body></body></html>",
		"no doctype":         "|<h1>a</h1>",
		"empty":              "|",
		"no head":            "<!doctype html>\n<html>\n|<body><header>a</header>",
		"header is no head":  "<!doctype html>|<header>a</header>",
		"byte order mark":    "\uFEFF<!doctype html>|<p>a",
		"comments":           "<!-- <head> --><!--> <!doctype html><!-- b --!>\n|<p>a<!-- <head> -->",
		"open comment":       "<!doctype html>|<!-- never ends <head>",
		"xml declaration":    `<?xml version="1.0"?><!DOCTYPE html PUBLIC "a" "b"><html xmlns="c"><head>|<p>`,
		"quoted attributes":  `<html data-a="1 > 0" data-b='</head>'><HEAD class=x>|<p>a`,
		"attributes on line": "<html\n  lang=en\n><head\n>|",
		"latin-1":            "<!doctype html><!-- \xfc --><head>|\xfc",
		"head in the text":   "|a <head> b",
	} {
		before, after, _ := strings.Cut(page, "|")
		want := before + `<script src="http://127.0.0.1:1/x/page.js"></script>` + after
		if got := string(withScript([]byte(before+after), "http://127.0.0.1:1/x/page.js")); got != want {
			t.Errorf("%s:\ngot  %q\nwant %q", name, got, want)
		}
	}
}

func TestDecode(t *testing.T) {
	const page = "<!doctype html><p>Grüße 日本語 🎨"
	in := func(order binary.AppendByteOrder) string {
		out := order.AppendUint16(nil, 0xFEFF)
		for _, unit := range utf16.Encode([]rune(page)) {
			out = order.AppendUint16(out, unit)
		}
		return string(out)
	}
	for name, test := range map[string]struct{ source, text, charset string }{
		"utf-8":                  {page, page, "; charset=utf-8"},
		"utf-16, little endian":  {in(binary.LittleEndian), page, "; charset=utf-8"},
		"utf-16, big endian":     {in(binary.BigEndian), page, "; charset=utf-8"},
		"utf-16, cut in the end": {in(binary.LittleEndian) + "x", page, "; charset=utf-8"},
		"another one":            {"<p>Gr\xfc\xdfe", "<p>Gr\xfc\xdfe", ""},
	} {
		text, charset := decode([]byte(test.source))
		if string(text) != test.text || charset != test.charset {
			t.Errorf("%s: got %q and %q, want %q and %q", name, text, charset, test.text, test.charset)
		}
	}
}
