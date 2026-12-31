package docx

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// escaper writes text so that Markdown shows it as it is.
type escaper struct {
	out   strings.Builder
	where setting
	// lineStart is whether nothing but space is before the next character in its line, where a
	// character can start a block, and digits whether only a number is.
	lineStart, digits bool
	// beforeLink is whether a link comes after the text.
	beforeLink bool
	// broken are positions in the text of the paragraph that have to be escaped anyway.
	broken   map[int]bool
	previous rune
}

// plainMarkdown returns a text without any look as Markdown.
func plainMarkdown(text string) string {
	w := escaper{where: inText}
	w.write(text, 0, false)
	return w.out.String()
}

// write writes a piece of a paragraph, which starts at a position of its text.
func (w *escaper) write(text string, position int, italic bool) {
	for i, r := range text {
		size := utf8.RuneLen(r)
		next, _ := utf8.DecodeRuneInString(text[i+max(size, 1):])
		last := i+max(size, 1) >= len(text)
		if r == '\n' {
			w.lineBreak()
			w.previous = r
			continue
		}
		if w.lineStart && (r == ' ' || r == '\t') {
			continue
		}
		if w.broken[position+i] || w.needsEscape(r, next, last, italic) {
			w.out.WriteByte('\\')
		}
		w.out.WriteRune(r)
		w.digits = (w.lineStart || w.digits) && r >= '0' && r <= '9'
		w.lineStart, w.previous = false, r
	}
}

func (w *escaper) lineBreak() {
	switch w.where {
	case inHeading:
		w.out.WriteByte(' ')
	case inCell:
		w.out.WriteString("<br>")
	default:
		end := "\\\n"
		if w.previous == '\\' {
			end = "  \n" // goldmark takes a third backslash for text
		}
		w.out.WriteString(end)
		w.lineStart = true
	}
}

func (w *escaper) needsEscape(r, next rune, last, italic bool) bool {
	switch r {
	case '\\', '`', '*', '[', ']', '<', '~', '|':
		return true
	case '_':
		return italic || last || !isWord(w.previous) || !isWord(next)
	case '&':
		return next == '#' || unicode.IsLetter(next)
	case '!':
		return last && w.beforeLink
	case '#':
		return w.lineStart || w.where == inHeading
	case '>', '+', '-', '=', ':':
		return w.lineStart
	case '.', ')':
		return w.digits
	}
	return false
}

// mark writes a mark of Markdown, which is punctuation for the character after it.
func (w *escaper) mark(mark string) {
	w.out.WriteString(mark)
	w.previous = '*'
}

func isWord(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// code writes code. A | in it would end the cell of a table.
func (w *escaper) code(text string) {
	w.out.WriteString(codeSpan(text, w.where))
	w.lineStart, w.digits, w.previous = false, false, '`'
}

func codeSpan(text string, where setting) string {
	if where == inCell {
		text = strings.ReplaceAll(text, "|", `\|`)
	}
	fence := strings.Repeat("`", longest(text, '`')+1)
	if strings.HasPrefix(text, "`") || strings.HasSuffix(text, "`") || strings.HasPrefix(text, " ") && strings.HasSuffix(text, " ") {
		text = " " + text + " "
	}
	return fence + text + fence
}
