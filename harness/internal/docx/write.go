package docx

import (
	"fmt"
	"io"
	"strconv"
	"strings"

	"github.com/yuin/goldmark/ast"
	extensions "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
)

// Lengths on the page are in twentieths of a point. The page is US Letter with margins of
// an inch.
const (
	textWidth  = 9360
	textHeight = 12960

	// step is how far a quote or a list is indented, and maxIndent leaves room for text in
	// something that is nested deeply.
	step      = 360
	maxIndent = 5760
	// codePadding is between the shade of a code block and its text.
	codePadding = 120
	// barGap is between the bar of a quote and its text, in points, and maxBarGap is the most
	// that Word allows.
	barGap    = 10
	maxBarGap = 31
)

// The styles in styles.xml.
const (
	styleHeading   = "Heading"
	styleList      = "ListParagraph"
	styleQuote     = "Quote"
	styleCodeBlock = "CodeBlock"
	styleCode      = "Code"
	styleRule      = "HorizontalRule"
	styleLink      = "Hyperlink"
	styleTable     = "TableGrid"
	styleTableHead = "TableHeading"
	styleTableText = "TableText"
)

// Options are what a document has besides its text.
type Options struct {
	// Title is the title in the properties of the document.
	Title string
	// Image returns the content of a picture that the text names. A name is what the text has,
	// with %20 and the like decoded unless it is a URL. Nil means that there are no pictures.
	Image func(name string) ([]byte, error)
}

// Write writes a Word document with the content of a Markdown text. A picture that
// opt.Image can't open, or that is not a PNG, JPEG or GIF, becomes its alt text. The same
// text always gives the same document.
func Write(w io.Writer, markdown []byte, opt Options) error {
	root := gfm.Parser().Parse(text.NewReader(markdown))
	d := &writer{
		source: markdown, image: opt.Image, tags: pairedTags(root, markdown),
		links: map[string]string{}, pictures: map[string]*picture{}, shared: map[string]int{},
	}
	d.blocks(root, place{})
	return d.save(w, opt.Title)
}

// writer collects the parts of a document while it goes through the Markdown.
type writer struct {
	source []byte
	image  func(name string) ([]byte, error)
	// tags are the names of the HTML elements that the text opens and closes.
	tags map[string]bool

	body strings.Builder
	// pending is text that all has the same look and is not in body yet.
	pending strings.Builder
	look    look

	relations []relation
	// links are the relations by the address that they lead to.
	links    map[string]string
	pictures map[string]*picture
	media    []*picture
	drawn    int
	// room is how wide a picture can be in the paragraph that is being written.
	room int

	abstractLists, lists strings.Builder
	listCount            int
	// shared are the lists without numbers, which need only one definition for each indent.
	shared map[string]int
}

// place is where a block is.
type place struct {
	// style is the style of a paragraph that has none of its own.
	style string
	// indent is the distance from the margin to the text, and quoteIndent that of the
	// innermost quote. hang is how far the mark of a list stands out.
	indent, quoteIndent, hang int
	quotes, lists             int
	// loose is whether the items of the list have space between them.
	loose bool
	align string
	mark  *mark
	// room is the width of a table cell.
	room int
}

// mark is the bullet or number of a list item. The first paragraph of the item takes it.
type mark struct {
	list, level int
	// label is a number that Word can't count to, so that it is part of the text.
	label string
	taken bool
}

func (at place) marked() bool { return at.mark != nil && !at.mark.taken }

// width is what is left of the width of the text.
func (at place) width() int {
	if at.room > 0 {
		return at.room
	}
	return textWidth - at.indent
}

func (d *writer) printf(format string, values ...any) { fmt.Fprintf(&d.body, format, values...) }

func (d *writer) blocks(parent ast.Node, at place) {
	for n := parent.FirstChild(); n != nil; n = n.NextSibling() {
		d.block(n, at)
		if next := n.NextSibling(); n.Kind() == extensions.KindTable || next != nil && isCode(n) && isCode(next) {
			d.space()
		}
	}
}

func isCode(n ast.Node) bool {
	return n.Kind() == ast.KindCodeBlock || n.Kind() == ast.KindFencedCodeBlock
}

// space keeps apart what Word would join: two tables, or two paragraphs with a shade. A
// document must not end with a table either.
func (d *writer) space() {
	d.body.WriteString(`<w:p><w:pPr><w:spacing w:before="0" w:after="0" w:line="200" w:lineRule="exact"/></w:pPr></w:p>`)
}

func (d *writer) block(n ast.Node, at place) {
	switch n := n.(type) {
	case *ast.Paragraph, *ast.TextBlock:
		d.paragraph(at.style, at, func() { d.inlines(n, look{}) })
	case *ast.Heading:
		d.paragraph(styleHeading+strconv.Itoa(n.Level), at, func() { d.inlines(n, look{}) })
	case *ast.CodeBlock, *ast.FencedCodeBlock:
		d.code(string(n.Lines().Value(d.source)), at)
	case *ast.Blockquote:
		at.style = styleQuote
		at.quotes++
		at.indent = min(at.indent+step, maxIndent)
		at.quoteIndent = at.indent
		d.blocks(n, at)
	case *ast.List:
		d.list(n, at)
	case *ast.ThematicBreak:
		d.settle(at)
		d.paragraph(styleRule, at, func() {})
	case *ast.HTMLBlock:
		d.htmlBlock(n, at)
	case *extensions.Table:
		d.settle(at)
		d.table(n, at)
	default:
		d.blocks(n, at)
	}
}

// settle gives the mark of a list item to an empty paragraph, before a block that can't
// have a mark.
func (d *writer) settle(at place) {
	if at.marked() {
		d.paragraph(at.style, at, func() {})
	}
}

// code writes a code block as one paragraph, so that its shade has no gaps.
func (d *writer) code(code string, at place) {
	d.paragraph(styleCodeBlock, at, func() { d.write(strings.TrimSuffix(code, "\n"), look{}) })
}

// paragraph writes a paragraph with what content adds to it.
func (d *writer) paragraph(style string, at place, content func()) {
	marked := at.marked()
	d.room = at.width()
	d.body.WriteString("<w:p>")
	if properties := properties(style, at); properties != "" {
		d.printf("<w:pPr>%s</w:pPr>", properties)
	}
	if marked {
		at.mark.taken = true
		if at.mark.label != "" {
			d.write(at.mark.label+"\t", look{})
		}
	}
	content()
	d.flush()
	d.body.WriteString("</w:p>")
}

// properties returns the properties of a paragraph, in the order that Word wants. What the
// style or the list already says is left out, so that a change to those has an effect.
func properties(style string, at place) string {
	var out strings.Builder
	if style != "" {
		fmt.Fprintf(&out, `<w:pStyle w:val="%s"/>`, style)
	}
	left, usual := at.indent, 0
	switch style {
	case styleQuote:
		usual = step
	case styleCodeBlock:
		left, usual = left+codePadding, codePadding
	}
	marked := at.marked()
	if marked {
		fmt.Fprintf(&out, `<w:numPr><w:ilvl w:val="%d"/><w:numId w:val="%d"/></w:numPr>`, at.mark.level, at.mark.list)
		left = at.indent - at.hang
	}
	if at.quotes > 1 || at.quotes == 1 && (style != styleQuote || left != usual) {
		out.WriteString(bar(at.quotes, left-at.quoteIndent, style))
	}
	if !marked && left != usual {
		fmt.Fprintf(&out, `<w:ind w:left="%d"/>`, left)
	}
	if style == styleList && at.loose {
		out.WriteString(`<w:contextualSpacing w:val="0"/>`)
	}
	if at.align != "" {
		fmt.Fprintf(&out, `<w:jc w:val="%s"/>`, at.align)
	}
	return out.String()
}

// bar returns the border of a paragraph in a quote. A quote in a quote has two lines, and
// one in that has three, which is all that Word has. inset is how far the paragraph is from
// the text of the quote.
func bar(quotes, inset int, style string) string {
	line := [...]string{`w:val="single" w:sz="18"`, `w:val="double" w:sz="8"`, `w:val="triple" w:sz="8"`}[min(quotes, 3)-1]
	gap := min(max(barGap+inset/20, 0), maxBarGap)
	left := fmt.Sprintf(`<w:left %s w:space="%d" w:color="C4C9D1"/>`, line, gap)
	if style == styleCodeBlock {
		return `<w:pBdr><w:top w:val="nil"/>` + left + `<w:bottom w:val="nil"/><w:right w:val="nil"/></w:pBdr>`
	}
	return "<w:pBdr>" + left + "</w:pBdr>"
}
