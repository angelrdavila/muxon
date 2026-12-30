package preview

import (
	"bytes"
	"encoding/binary"
	"html/template"
	"regexp"
	"unicode/utf16"
	"unicode/utf8"
)

// prolog is what may come before the content of an HTML file: a byte order mark, comments,
// the doctype and the start of html and head.
var prolog = regexp.MustCompile(`(?is)^\x{FEFF}?(?:\s+|<!--(?:-?>|.*?--!?>)|<\?[^>]*>|<!doctype[^>]*>|<(?:html|head)(?:\s(?:"[^"]*"|'[^']*'|[^'">])*)?>)*`)

// decode returns an HTML file in an encoding that a script tag can be added to, and the
// charset for its type. Without a charset the browser goes by what the file says itself.
func decode(source []byte) (text []byte, charset string) {
	const isUTF8 = "; charset=utf-8"
	var order binary.ByteOrder
	switch {
	case bytes.HasPrefix(source, []byte{0xFF, 0xFE}):
		order = binary.LittleEndian
	case bytes.HasPrefix(source, []byte{0xFE, 0xFF}):
		order = binary.BigEndian
	case utf8.Valid(source):
		return source, isUTF8
	default:
		return source, ""
	}
	units := make([]uint16, 0, len(source)/2)
	for rest := source[2:]; len(rest) >= 2; rest = rest[2:] {
		units = append(units, order.Uint16(rest))
	}
	return []byte(string(utf16.Decode(units))), isUTF8
}

// withScript adds a script tag where it runs before anything else in the page, and where it
// changes neither the mode of the page nor the lines of the file.
func withScript(text []byte, script string) []byte {
	at := len(prolog.Find(text))
	tag := `<script src="` + template.HTMLEscapeString(script) + `"></script>`
	out := make([]byte, 0, len(text)+len(tag))
	out = append(out, text[:at]...)
	out = append(out, tag...)
	return append(out, text[at:]...)
}
