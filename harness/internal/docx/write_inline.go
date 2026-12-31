package docx

import (
	"bytes"
	"fmt"
	"html"
	"net/url"
	"strings"

	"github.com/yuin/goldmark/ast"
	extensions "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/util"
)

func (d *writer) inlines(parent ast.Node, look look) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		d.inline(n, look)
	}
}

func (d *writer) inline(n ast.Node, l look) {
	switch n := n.(type) {
	case *ast.Text:
		d.text(n, l)
	case *ast.String:
		d.write(string(n.Value), l)
	case *ast.CodeSpan:
		l.code = true
		d.write(d.plain(n), l)
	case *ast.Emphasis:
		l.bold, l.italic = l.bold || n.Level == 2, l.italic || n.Level == 1
		d.inlines(n, l)
	case *extensions.Strikethrough:
		l.strike = true
		d.inlines(n, l)
	case *ast.Link:
		d.link(decode(n.Destination), l, func(inside look) { d.inlines(n, inside) })
	case *ast.AutoLink:
		address := string(n.URL(d.source))
		if n.AutoLinkType == ast.AutoLinkEmail && !strings.HasPrefix(strings.ToLower(address), "mailto:") {
			address = "mailto:" + address
		}
		d.link(address, l, func(inside look) { d.write(string(n.Label(d.source)), inside) })
	case *ast.Image:
		d.picture(pictureName(decode(n.Destination)), d.plain(n), l)
	case *ast.RawHTML:
		d.tag(string(n.Segments.Value(d.source)), l)
	case *extensions.TaskCheckBox:
		d.checkbox(n)
	default:
		d.inlines(n, l)
	}
}

func (d *writer) text(n *ast.Text, l look) {
	value := n.Segment.Value(d.source)
	if n.IsRaw() {
		d.write(string(value), l)
	} else {
		d.write(decode(value), l)
	}
	switch {
	case n.HardLineBreak():
		d.write("\n", l)
	case n.SoftLineBreak():
		d.write(" ", l)
	}
}

// plain returns the text in an inline element without its formatting.
func (d *writer) plain(parent ast.Node) string {
	var out strings.Builder
	_ = ast.Walk(parent, func(n ast.Node, entering bool) (ast.WalkStatus, error) { // the function has no errors
		text, ok := n.(*ast.Text)
		if !ok || !entering {
			return ast.WalkContinue, nil
		}
		value := text.Segment.Value(d.source)
		if parent.Kind() == ast.KindCodeSpan {
			out.Write(bytes.ReplaceAll(value, []byte("\n"), []byte(" ")))
			return ast.WalkContinue, nil
		}
		out.WriteString(decode(value))
		if text.SoftLineBreak() || text.HardLineBreak() {
			out.WriteByte(' ')
		}
		return ast.WalkContinue, nil
	})
	return out.String()
}

// decode returns what a Markdown text says once its escapes and entities are resolved.
func decode(source []byte) string {
	var out strings.Builder
	for i := 0; i < len(source); {
		if source[i] == '\\' && i+1 < len(source) && util.IsPunct(source[i+1]) {
			out.WriteByte(source[i+1])
			i += 2
			continue
		}
		if source[i] == '&' {
			if found := entity.Find(source[i:]); found != nil {
				out.WriteString(html.UnescapeString(string(found)))
				i += len(found)
				continue
			}
		}
		out.WriteByte(source[i])
		i++
	}
	return out.String()
}

// pictureName returns the name of a picture for [Options].
func pictureName(destination string) string {
	if parsed, err := url.Parse(destination); err != nil || parsed.Scheme != "" {
		return destination
	}
	if name, err := url.PathUnescape(destination); err == nil {
		return name
	}
	return destination
}

// link writes a link around content, which gets the look of the text in it. An address that
// does not lead to the web makes no link.
func (d *writer) link(address string, outside look, content func(inside look)) {
	address, ok := webAddress(address)
	if !ok {
		content(outside)
		return
	}
	d.flush()
	if d.links[address] == "" {
		d.links[address] = d.relate("hyperlink", address, true)
	}
	d.printf(`<w:hyperlink r:id="%s" w:history="1">`, d.links[address])
	inside := outside
	inside.link = address
	content(inside)
	d.flush()
	d.body.WriteString("</w:hyperlink>")
}

// write adds text. A \n in it is a line break.
func (d *writer) write(text string, look look) {
	if text == "" {
		return
	}
	if look != d.look {
		d.flush()
		d.look = look
	}
	d.pending.WriteString(text)
}

// flush writes the pending text as one run.
func (d *writer) flush() {
	if d.pending.Len() == 0 {
		return
	}
	d.body.WriteString("<w:r>")
	d.body.WriteString(runProperties(d.look))
	rest := d.pending.String()
	for rest != "" {
		end := strings.IndexAny(rest, "\t\n")
		if end < 0 {
			end = len(rest)
		}
		if end > 0 {
			d.printf(`<w:t xml:space="preserve">%s</w:t>`, escape(rest[:end]))
		}
		if end == len(rest) {
			break
		}
		if rest[end] == '\t' {
			d.body.WriteString("<w:tab/>")
		} else {
			d.body.WriteString("<w:br/>")
		}
		rest = rest[end+1:]
	}
	d.body.WriteString("</w:r>")
	d.pending.Reset()
}

// runProperties returns the properties of a run, in the order that Word wants.
func runProperties(l look) string {
	var out strings.Builder
	switch {
	case l.code:
		fmt.Fprintf(&out, `<w:rStyle w:val="%s"/>`, styleCode)
	case l.link != "":
		fmt.Fprintf(&out, `<w:rStyle w:val="%s"/>`, styleLink)
	}
	if l.bold {
		out.WriteString("<w:b/><w:bCs/>")
	}
	if l.italic {
		out.WriteString("<w:i/><w:iCs/>")
	}
	if l.strike {
		out.WriteString("<w:strike/>")
	}
	if l.code && l.link != "" {
		out.WriteString(`<w:color w:val="0563C1"/><w:u w:val="single"/>`)
	}
	if out.Len() == 0 {
		return ""
	}
	return "<w:rPr>" + out.String() + "</w:rPr>"
}

// checkbox writes the box of a task, which Word lets the user click.
func (d *writer) checkbox(n *extensions.TaskCheckBox) {
	state, box := 0, unchecked
	if n.IsChecked {
		state, box = 1, checked
	}
	d.flush()
	d.printf(`<w:sdt><w:sdtPr><w14:checkbox><w14:checked w14:val="%d"/><w14:checkedState w14:val="%X" w14:font="Segoe UI Symbol"/><w14:uncheckedState w14:val="%X" w14:font="Segoe UI Symbol"/></w14:checkbox></w:sdtPr><w:sdtContent><w:r><w:rPr><w:rFonts w:ascii="Segoe UI Symbol" w:hAnsi="Segoe UI Symbol" w:eastAsia="Segoe UI Symbol" w:cs="Segoe UI Symbol"/></w:rPr><w:t>%c</w:t></w:r></w:sdtContent></w:sdt>`, state, checked, unchecked, box)
	after := "\t"
	if item := n.Parent().Parent(); item != nil {
		if list, ok := item.Parent().(*ast.List); ok && list.IsOrdered() {
			after = " "
		}
	}
	d.write(after, look{})
}
