package docx

import (
	"strings"
	"unicode/utf8"
)

// line is the text of a paragraph, in which \n is a line break, and the look of its parts.
type line struct {
	text  strings.Builder
	parts []part
	// from and to are the ends of the text that counts.
	from, to int
}

// part is the text up to an end, from that of the part before.
type part struct {
	end  int
	look look
}

func (l *line) add(text string, look look) {
	l.text.WriteString(text)
	l.to = l.text.Len()
	if last := len(l.parts) - 1; last >= 0 && l.parts[last].look == look {
		l.parts[last].end = l.to
		return
	}
	l.parts = append(l.parts, part{l.to, look})
}

// each calls visit with the parts of the text that counts.
func (l *line) each(visit func(start, end int, look look)) {
	start := 0
	for _, p := range l.parts {
		if from, to := max(start, l.from), min(p.end, l.to); from < to {
			visit(from, to, p.look)
		}
		start = p.end
	}
}

const blanks = " \t\n"

// trim leaves out the space around the text.
func (l *line) trim() {
	text := l.text.String()[l.from:l.to]
	l.to = l.from + len(strings.TrimRight(text, blanks))
	l.from = min(l.from+len(text)-len(strings.TrimLeft(text, blanks)), l.to)
}

func (l *line) isEmpty() bool { return l.from >= l.to }

// isCode reports whether all of the text is code.
func (l *line) isCode() bool {
	code := !l.isEmpty()
	l.each(func(start, end int, look look) {
		if !look.code && strings.TrimSpace(l.text.String()[start:end]) != "" {
			code = false
		}
	})
	return code
}

// start returns the first character of the text and the one after it, which is 0 at the end.
func (l *line) start() (string, rune) {
	text := l.text.String()[l.from:l.to]
	_, size := utf8.DecodeRuneInString(text)
	if size == len(text) {
		return text, 0
	}
	after, _ := utf8.DecodeRuneInString(text[size:])
	return text[:size], after
}

// cutBox leaves out the box that a text starts with, if any.
func (l *line) cutBox() {
	if box, _ := l.start(); boxOf(box) != "" {
		l.from += len(box)
		text := l.text.String()[l.from:l.to]
		l.from += len(text) - len(strings.TrimLeft(text, blanks+"\u00a0"))
	}
}
