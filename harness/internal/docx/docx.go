// Package docx writes Markdown as a Word document, and reads a Word document as Markdown.
// The Markdown is the kind that GitHub knows.
//
// A written document uses what word processors have of their own: heading styles, numbered
// lists, tables and links. So it can be edited, and gets a table of contents. The fonts are
// ones that every system has, or replaces with fonts of the same width.
//
// A document to read is untrusted, and may come from any program in any language. So what a
// style does counts more than its name: a heading is what has an outline level, and code is
// what has a font of fixed width.
package docx

import (
	"encoding/xml"
	"net/url"
	"regexp"
	"strings"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/util"
)

const (
	unchecked = '☐'
	checked   = '☑'
	// crossed is how Word itself shows a box that is checked.
	crossed = '☒'
)

// lastLevel is the deepest level of a list. Word has nine of them.
const lastLevel = 8

var (
	gfm = goldmark.New(goldmark.WithExtensions(extension.GFM))

	entity = regexp.MustCompile(`^&(?:#[0-9]{1,7}|#[xX][0-9a-fA-F]{1,6}|[A-Za-z][A-Za-z0-9]{1,31});`)
)

// look is how a piece of text is shown. link is the address that it leads to.
type look struct {
	bold, italic, strike, code bool
	link                       string
}

// webAddress returns an address in the form that both a document and Markdown can hold. It
// reports false for one that does not lead to a web site or to a mailbox.
func webAddress(address string) (string, bool) {
	address = strings.TrimSpace(address)
	parsed, err := url.Parse(string(util.URLEscape([]byte(address), false)))
	if err != nil {
		return "", false
	}
	switch strings.ToLower(parsed.Scheme) {
	case "http", "https":
		if parsed.Host == "" {
			return "", false
		}
	case "mailto":
		if parsed.Opaque == "" {
			return "", false
		}
	default:
		return "", false
	}
	return parsed.String(), true
}

// escape returns text for the content of an XML element or attribute, without the
// characters that XML can't hold.
func escape(text string) string {
	var out strings.Builder
	_ = xml.EscapeText(&out, []byte(strings.Map(allowed, text))) // a strings.Builder has no errors
	return out.String()
}

func allowed(r rune) rune {
	if r < 0x20 && r != '\t' && r != '\n' && r != '\r' || r == 0xFFFE || r == 0xFFFF {
		return -1
	}
	return r
}
