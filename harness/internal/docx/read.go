package docx

import (
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode"
)

// maxSpan is how many columns a cell can take.
const maxSpan = 63

// Markdown returns the text of a Word document as Markdown. The document can come from any
// program. A picture is only named, because the result has text only.
func Markdown(r io.ReaderAt, size int64) (string, error) {
	a, err := openArchive(r, size)
	if err != nil {
		return "", err
	}
	text, err := a.markdown()
	if err != nil {
		return "", damaged(err)
	}
	return text, nil
}

func (a *archive) markdown() (string, error) {
	main, err := a.document()
	if err != nil {
		return "", err
	}
	d, err := a.reader(main)
	if err != nil {
		return "", err
	}
	out := newOutline()
	root, err := a.read(main, func(e *elements, start xml.StartElement) error {
		return d.element(e, start, &flow{out: out})
	})
	if err != nil {
		return "", err
	}
	if root != "document" {
		return "", errNotWord
	}
	return render(append(out.root.children, d.endNotes()...)), nil
}

// reader is what the text of a document refers to.
type reader struct {
	styles styleSet
	lists  listSet
	fixed  map[string]bool
	links  map[string]link

	fields []field
	// commands is how many of the fields are still at their command, which is not shown.
	commands int

	// notes are the footnotes and endnotes by their kind and id, and noted those that the text
	// has come to.
	notes map[string][]*node
	noted [][]*node
}

// field is a field, such as a link or a page number.
type field struct {
	command strings.Builder
	link    string
	result  bool
}

func (a *archive) reader(main string) (*reader, error) {
	links, err := a.relations(main)
	if err != nil {
		return nil, err
	}
	d := &reader{links: links, notes: map[string][]*node{}}
	parts := map[string]string{}
	for _, found := range links {
		if !found.external {
			parts[found.kind] = found.target
		}
	}
	if d.styles, err = a.styles(parts["styles"]); err != nil {
		return nil, err
	}
	if d.lists, err = a.lists(parts["numbering"]); err != nil {
		return nil, err
	}
	if d.fixed, err = a.fixedFonts(parts["fontTable"]); err != nil {
		return nil, err
	}
	// In a document that is all in such a font, the font does not say that something is code.
	if d.isFixed(d.styles.usualFont()) {
		d.fixed = nil
	}
	for _, kind := range []string{"footnote", "endnote"} {
		if err := d.readNotes(a, kind, parts[kind+"s"]); err != nil {
			return nil, err
		}
	}
	return d, nil
}

func (d *reader) readNotes(a *archive, kind, part string) error {
	if part == "" {
		return nil
	}
	own, err := a.relations(part)
	if err != nil {
		return err
	}
	main := d.links
	d.links = own
	defer func() { d.links = main }()
	_, err = a.read(part, func(e *elements, start xml.StartElement) error {
		out := newOutline()
		f := &flow{out: out}
		err := e.inside(func(start xml.StartElement) error { return d.element(e, start, f) })
		d.notes[kind+attribute(start, "id")] = out.root.children
		return err
	})
	if errors.Is(err, errMissing) {
		return nil
	}
	return err
}

// endNotes returns the notes that the text refers to, in that order, below a line.
func (d *reader) endNotes() []*node {
	if len(d.noted) == 0 {
		return nil
	}
	all := []*node{{kind: ruleNode}}
	for i, note := range d.noted {
		label := noteLabel(i + 1)
		if len(note) == 0 || note[0].kind != paragraphNode {
			all = append(all, &node{kind: paragraphNode, label: label})
		} else {
			note[0].label = label
		}
		all = append(all, note...)
	}
	return all
}

func noteLabel(number int) string { return fmt.Sprintf("[%d]", number) }

// flow is where the reader is in a text: in the body, in a cell, or in a paragraph of those.
type flow struct {
	out *outline
	// paragraph is nil between paragraphs.
	paragraph *paragraph
	look      look
	hidden    bool
	// sign stands before the next text, as in a formula.
	sign    string
	drawing *drawing
}

// paragraph is a paragraph that is being read.
type paragraph struct {
	properties paragraphProperties
	line       line
	// fixed is whether the style has a font for code, and inline whether a run has a style for
	// code.
	fixed, inline bool
	// rule is whether the paragraph has a line that is drawn across the page.
	rule bool
	// boxes are the text boxes and the like, which are shown after the paragraph.
	boxes []*node
}

// drawing is a picture or a shape.
type drawing struct {
	alt             string
	picture, hasBox bool
}

// textless are elements that hold no text for a reader. The text in any other element that
// is not known is shown.
var textless = names("pPr rPr sectPr tblPr tblGrid tblPrEx trPr tcPr sdtPr sdtEndPr ctrlPr del moveFrom delText delInstrText rt Fallback")

// signs are what a formula shows with lines and positions.
var signs = map[string]string{"den": "/", "sup": "^", "sub": "_"}

// element reads an element of the text.
func (d *reader) element(e *elements, start xml.StartElement, f *flow) error {
	name := start.Name.Local
	switch {
	case textless[name]:
		return nil
	case name == "p" || name == "r" && f.paragraph == nil:
		return d.readParagraph(e, f)
	case name == "tbl":
		return d.readTable(e, f)
	case name == "r":
		return d.readRun(e, f)
	case f.paragraph != nil:
		return d.inline(e, start, f)
	}
	return d.descend(e, start, f)
}

// descend reads what is in an element that only holds others.
func (d *reader) descend(e *elements, start xml.StartElement, f *flow) error {
	switch start.Name.Local {
	case "AlternateContent":
		return d.alternatives(e, f)
	case "altChunk":
		return d.readEmbedded(f)
	}
	return e.inside(func(start xml.StartElement) error { return d.element(e, start, f) })
}

// alternatives reads the first of the forms that a content has for different programs.
func (d *reader) alternatives(e *elements, f *flow) error {
	chosen := false
	return e.inside(func(start xml.StartElement) error {
		if chosen {
			return nil
		}
		chosen = true
		return e.inside(func(start xml.StartElement) error { return d.element(e, start, f) })
	})
}

// readEmbedded says that the document has another file at this place, which is not shown.
func (d *reader) readEmbedded(f *flow) error {
	n := &node{kind: paragraphNode}
	n.line.add("[another document]", look{italic: true})
	f.out.append(n)
	return nil
}

func (d *reader) readParagraph(e *elements, f *flow) error {
	p := &paragraph{}
	inner := &flow{out: f.out, paragraph: p, look: look{link: f.look.link}}
	styled := false
	style := func() {
		if !styled {
			styled = true
			p.fixed = d.isFixed(d.styleOf(p.properties).text.font)
			inner.look.code = p.fixed
		}
	}
	err := e.inside(func(start xml.StartElement) (err error) {
		if start.Name.Local == "pPr" {
			p.properties, err = readParagraphProperties(e)
			return err
		}
		style()
		return d.element(e, start, inner)
	})
	if err != nil {
		return err
	}
	style()
	if f.paragraph != nil {
		box := newOutline()
		d.place(p, box)
		f.paragraph.boxes = append(f.paragraph.boxes, box.root.children...)
		return nil
	}
	d.place(p, f.out)
	return nil
}

func (d *reader) styleOf(p paragraphProperties) style {
	if s, ok := d.styles.byID[p.style]; ok {
		return s
	}
	return d.styles.byID[d.styles.usual]
}

func (d *reader) isFixed(font string) bool { return font != "" && d.fixed[font] }

func (d *reader) readRun(e *elements, f *flow) error {
	outside, hidden := f.look, f.hidden
	defer func() { f.look, f.hidden = outside, hidden }()
	return e.inside(func(start xml.StartElement) error {
		if start.Name.Local != "rPr" {
			return d.element(e, start, f)
		}
		own, err := readTextProperties(e)
		if err != nil {
			return err
		}
		styled := d.styles.byID[own.style].text
		t := own.over(styled)
		f.look.bold, f.look.italic, f.look.strike = isOn(t.bold), isOn(t.italic), isOn(t.strike)
		f.hidden = isOn(t.hidden)
		if t.font != "" {
			f.look.code = d.isFixed(t.font)
		}
		if own.font == "" && f.look.code && !f.paragraph.fixed {
			f.paragraph.inline = true
		}
		return nil
	})
}

// inline reads an element in a paragraph.
func (d *reader) inline(e *elements, start xml.StartElement, f *flow) error {
	switch start.Name.Local {
	case "t":
		text, err := e.text()
		d.add(f, strings.Map(spaced, text))
		return err
	case "tab", "ptab":
		d.add(f, "\t")
	case "br", "cr":
		d.add(f, "\n")
	case "noBreakHyphen":
		d.add(f, "\u2011")
	case "sym":
		d.add(f, symbol(attribute(start, "char")))
	case "footnoteReference", "endnoteReference":
		d.note(strings.TrimSuffix(start.Name.Local, "Reference")+attribute(start, "id"), f)
	case "fldChar", "instrText", "fldSimple":
		return d.readField(e, start, f)
	case "hyperlink":
		return d.linked(e, d.address(start), f)
	case "drawing", "pict", "object":
		return d.readDrawing(e, f)
	case "docPr", "shape", "rect", "blip", "imagedata", "chart", "relIds", "txbxContent":
		return d.inDrawing(e, start, f)
	default:
		if sign := signs[start.Name.Local]; sign != "" {
			f.sign = sign
			defer func() { f.sign = "" }()
		}
		return d.descend(e, start, f)
	}
	return nil
}

// spaced turns the line ends in an XML file to spaces, which is what they mean there.
func spaced(r rune) rune {
	if r == '\n' || r == '\r' {
		return ' '
	}
	return r
}

// add adds text to the paragraph, if the document shows it.
func (d *reader) add(f *flow, text string) {
	if f.hidden || d.commands > 0 || text == "" {
		return
	}
	if len(d.fields) > 0 && f.look.link == "" {
		f.look.link = d.fields[len(d.fields)-1].link
		defer func() { f.look.link = "" }()
	}
	f.paragraph.line.add(f.sign+text, f.look)
	f.sign = ""
}

// symbol returns a character that a document names by its number. The numbers that only a
// font for symbols gives a meaning to are shown as unknown.
func symbol(code string) string {
	value, err := strconv.ParseUint(code, 16, 32)
	if err != nil || value < ' ' || value > unicode.MaxRune || unicode.Is(unicode.Co, rune(value)) {
		return string(unicode.ReplacementChar)
	}
	return string(rune(value))
}

// note adds the number of a footnote or an endnote.
func (d *reader) note(name string, f *flow) {
	note, ok := d.notes[name]
	if !ok || f.hidden || d.commands > 0 {
		return
	}
	delete(d.notes, name)
	d.noted = append(d.noted, note)
	d.add(f, noteLabel(len(d.noted)))
}

func (d *reader) address(start xml.StartElement) string {
	found := d.links[attribute(start, "id")]
	if !found.external {
		return ""
	}
	if anchor := attribute(start, "anchor"); anchor != "" && !strings.Contains(found.target, "#") {
		return found.target + "#" + anchor
	}
	return found.target
}

// linked reads what is in a link. One that does not lead to the web is only text.
func (d *reader) linked(e *elements, address string, f *flow) error {
	outside := f.look.link
	defer func() { f.look.link = outside }()
	if safe, ok := webAddress(address); ok {
		f.look.link = safe
	}
	return e.inside(func(start xml.StartElement) error { return d.element(e, start, f) })
}

// readField reads a part of a field. A field has a command and then a result, which can go
// over many runs and paragraphs.
func (d *reader) readField(e *elements, start xml.StartElement, f *flow) error {
	last := len(d.fields) - 1
	switch start.Name.Local {
	case "fldSimple":
		return d.linked(e, fieldAddress(attribute(start, "instr")), f)
	case "instrText":
		text, err := e.text()
		if last >= 0 && !d.fields[last].result {
			d.fields[last].command.WriteString(text)
		}
		return err
	}
	switch kind := attribute(start, "fldCharType"); {
	case kind == "begin":
		d.fields = append(d.fields, field{})
		d.commands++
	case kind == "separate" && last >= 0 && !d.fields[last].result:
		d.fields[last].result = true
		d.commands--
		if address, ok := webAddress(fieldAddress(d.fields[last].command.String())); ok {
			d.fields[last].link = address
		} else if last > 0 {
			d.fields[last].link = d.fields[last-1].link
		}
	case kind == "end" && last >= 0:
		if !d.fields[last].result {
			d.commands--
		}
		d.fields = d.fields[:last]
	}
	return nil
}

// fieldAddress returns the address in the command of a field, if it makes a link to one.
func fieldAddress(command string) string {
	words := fieldWords(command)
	if len(words) == 0 || !strings.EqualFold(words[0], "HYPERLINK") {
		return ""
	}
	address, anchor := "", ""
	for i := 1; i < len(words); i++ {
		switch words[i] {
		case `\l`, `\o`, `\t`:
			if words[i] == `\l` && i+1 < len(words) {
				anchor = "#" + words[i+1]
			}
			i++
		case `\m`, `\n`, `\h`:
		default:
			address = words[i]
		}
	}
	if address == "" || strings.Contains(address, "#") {
		return address
	}
	return address + anchor
}

// fieldWords splits a command into words. Quotes keep words together.
func fieldWords(command string) []string {
	var words []string
	quoted := false
	for _, part := range strings.Split(command, `"`) {
		if quoted {
			words = append(words, strings.ReplaceAll(part, `\\`, `\`))
		} else {
			words = append(words, strings.Fields(part)...)
		}
		quoted = !quoted
	}
	return words
}

func (d *reader) readDrawing(e *elements, f *flow) error {
	outside, shown := f.drawing, &drawing{}
	f.drawing = shown
	err := e.inside(func(start xml.StartElement) error { return d.element(e, start, f) })
	f.drawing = outside
	if shown.picture || shown.alt != "" && !shown.hasBox {
		look := f.look
		look.italic, look.code = true, false
		label := "[picture]"
		if alt := strings.Join(strings.Fields(shown.alt), " "); alt != "" {
			label = "[picture: " + alt + "]"
		}
		if !f.hidden && d.commands == 0 {
			f.paragraph.line.add(label, look)
		}
	}
	return err
}

func (d *reader) inDrawing(e *elements, start xml.StartElement, f *flow) error {
	if f.drawing == nil {
		return d.descend(e, start, f)
	}
	switch start.Name.Local {
	case "blip", "imagedata", "chart", "relIds":
		f.drawing.picture = true
	case "txbxContent":
		f.drawing.hasBox = true
	case "rect":
		if value, ok := lookup(start, "hr"); ok && isTrue(value) && value != "f" {
			f.paragraph.rule = true
		}
	}
	for _, name := range []string{"descr", "alt"} {
		if f.drawing.alt == "" {
			f.drawing.alt = attribute(start, name)
		}
	}
	return d.descend(e, start, f)
}

func (d *reader) readTable(e *elements, f *flow) error {
	t := &node{kind: tableNode}
	indent := 0
	var part func(start xml.StartElement) error
	part = func(start xml.StartElement) error {
		switch name := start.Name.Local; {
		case name == "tblPr":
			return e.inside(func(start xml.StartElement) error {
				if width := length(attribute(start, "w")); start.Name.Local == "tblInd" && width != nil {
					indent = *width
				}
				return nil
			})
		case name == "tr":
			row, deleted, err := d.readRow(e)
			if !deleted && len(row) > 0 {
				t.rows = append(t.rows, row)
			}
			return err
		case textless[name]:
			return nil
		}
		return e.inside(part)
	}
	if err := e.inside(part); err != nil || len(t.rows) == 0 {
		return err
	}
	// A table with one cell is a box around its text.
	content := []*node{t}
	if len(t.rows) == 1 && len(t.rows[0]) == 1 {
		content = t.rows[0][0].children
	}
	if f.paragraph != nil {
		f.paragraph.boxes = append(f.paragraph.boxes, content...)
		return nil
	}
	f.out.table(content, indent)
	return nil
}

func (d *reader) readRow(e *elements) (row []*node, deleted bool, err error) {
	var part func(start xml.StartElement) error
	part = func(start xml.StartElement) error {
		switch name := start.Name.Local; {
		case name == "trPr":
			return e.inside(func(start xml.StartElement) error {
				switch start.Name.Local {
				case "del":
					deleted = true
				case "gridBefore":
					if before := columns(start); before > 0 {
						row = append(row, &node{kind: cellNode, covered: before - 1})
					}
				}
				return nil
			})
		case name == "tc":
			cell, err := d.readCell(e)
			row = append(row, cell)
			return err
		case textless[name]:
			return nil
		}
		return e.inside(part)
	}
	err = e.inside(part)
	return row, deleted, err
}

// columns returns a number of columns.
func columns(start xml.StartElement) int {
	count := number(attribute(start, "val"))
	if count == nil {
		return 0
	}
	return min(max(*count, 0), maxSpan)
}

func (d *reader) readCell(e *elements) (*node, error) {
	f := &flow{out: newOutline()}
	covered, merged := 0, false
	err := e.inside(func(start xml.StartElement) error {
		if start.Name.Local != "tcPr" {
			return d.element(e, start, f)
		}
		return e.inside(func(start xml.StartElement) error {
			switch start.Name.Local {
			case "gridSpan":
				covered = max(columns(start)-1, 0)
			case "vMerge", "hMerge":
				merged = attribute(start, "val") != "restart"
			}
			return nil
		})
	})
	cell := f.out.root
	if merged {
		cell = &node{}
	}
	cell.kind, cell.covered = cellNode, covered
	return cell, err
}
