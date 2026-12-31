package docx

import (
	"cmp"
	"strings"
)

type nodeKind int

const (
	groupNode nodeKind = iota
	paragraphNode
	headingNode
	codeNode
	ruleNode
	quoteNode
	listNode
	itemNode
	tableNode
	cellNode
)

// node is a block of a text, or a group of them.
type node struct {
	kind nodeKind
	// level is that of a heading, from 1, and number that of an item in an ordered list.
	level, number int
	ordered       bool
	// task is the box of an item, as Markdown has it.
	task string
	// label stands before the text, such as the number of a heading.
	label string
	align string
	line  line
	code  string

	children []*node
	rows     [][]*node
	// covered is how many more columns a cell takes.
	covered int
}

// outline puts paragraphs in the lists and quotes that they belong to. A document only has
// one paragraph after the other, with a level or an indent.
type outline struct {
	root *node
	// lists are the lists that can go on, each in an item of the one before. quotes is how
	// many quotes are around them.
	lists  []openList
	quotes int
	// open is the code block that the next line of code belongs to, and blank how many empty
	// lines come before that.
	open  *node
	blank int
}

type openList struct {
	list, item    *node
	level, indent int
	from          *definition
}

// depth compares how deep a list is with the place of another item. The levels of two lists
// say nothing about each other when their indents differ: Word has styles for deeper items
// that are lists of their own.
func (l openList) depth(in *listed, indent int) int {
	if l.from != in.from && l.indent != indent {
		return cmp.Compare(l.indent, indent)
	}
	return cmp.Compare(l.level, in.level)
}

func newOutline() *outline { return &outline{root: &node{kind: groupNode}} }

// block is a paragraph and where it belongs.
type block struct {
	*paragraph
	node *node
	// in is nil outside a list.
	in             *listed
	quotes, indent int
	borders        borders
}

// place adds a paragraph to an outline.
func (d *reader) place(p *paragraph, out *outline) {
	b := d.block(p)
	switch {
	case b.in != nil:
		out.addItem(b)
	case b.node.line.isEmpty() && b.node.label == "":
		out.addEmpty(b)
	default:
		out.add(b.node, b.quotes, b.indent)
	}
	if len(p.boxes) > 0 {
		out.append(p.boxes...)
	}
}

func (d *reader) block(p *paragraph) block {
	own, base := p.properties, d.styleOf(p.properties).paragraph
	all := own.over(base)
	if all.style == "" {
		all.style = d.styles.usual
	}
	n := &node{kind: paragraphNode, line: p.line, align: all.align}
	n.line.trim()
	b := block{paragraph: p, node: n, in: d.lists.count(all, d.styles), quotes: all.borders.quotes(), borders: all.borders}
	if b.quotes == 0 && all.quote {
		b.quotes = 1
	}
	if b.in != nil && b.in.isUnseen() && taskOf(&n.line, b.in) == "" {
		b.in = nil
	}
	if n.level = headingLevel(all.outline); n.level > 0 {
		n.kind = headingNode
		// A template may give its headings a bar.
		b.quotes = own.borders.quotes()
		if b.in != nil && !b.in.isBullet() {
			n.label, b.in = strings.TrimSpace(b.in.text), nil
		}
	} else if n.line.isCode() && (p.fixed || !p.inline && b.in == nil) {
		n.kind, n.code = codeNode, n.line.text.String()
	}
	b.indent = indentOf(own, base, b.in)
	return b
}

// headingLevel returns the level of a heading in Markdown, or 0 for other text.
func headingLevel(outline *int) int {
	if outline == nil || *outline < 0 || *outline >= bodyText {
		return 0
	}
	return min(*outline+1, 6)
}

// indentOf returns how far the text of a paragraph is from the margin. The list of a style
// counts less than the style itself.
func indentOf(own, base paragraphProperties, in *listed) int {
	var list *int
	if in != nil {
		list = in.indent
	}
	values := []*int{own.indent, list, base.indent}
	if own.list == nil {
		values = []*int{own.indent, base.indent, list}
	}
	if indent := first(values...); indent != nil {
		return *indent
	}
	return 0
}

// taskOf returns the box of a list item, which is either its bullet or the start of its text.
func taskOf(l *line, in *listed) string {
	if box := boxOf(in.label); box != "" && in.isBullet() {
		return box
	}
	box, after := l.start()
	if after == 0 || after == ' ' || after == '\t' || after == '\u00a0' {
		return boxOf(box)
	}
	return ""
}

func boxOf(text string) string {
	switch text {
	case string(unchecked):
		return "[ ] "
	case string(checked), string(crossed):
		return "[x] "
	}
	return ""
}

// addItem adds a paragraph with the mark of a list.
func (o *outline) addItem(b block) {
	task := taskOf(&b.node.line, b.in)
	if b.node.kind == paragraphNode && task != "" {
		b.node.line.cutBox()
	}
	item := o.item(b.in, b.quotes, b.indent)
	item.task = task
	if !b.node.line.isEmpty() {
		item.children = append(item.children, b.node)
	}
	o.open = nil
	if b.node.kind == codeNode {
		o.open = b.node
	}
}

// addEmpty adds a paragraph without text, which can be a line across the page. Else it only
// separates.
func (o *outline) addEmpty(b block) {
	if b.rule || hasLine(b.borders.bottom) || hasLine(b.borders.top) {
		quotes := 0
		if hasLine(b.borders.left) && !hasLine(b.borders.right) {
			quotes = lines(*b.borders.left)
		}
		o.add(&node{kind: ruleNode}, quotes, b.indent)
		return
	}
	if b.fixed && o.open != nil {
		o.blank++
		return
	}
	o.open, o.blank = nil, 0
}

// add adds a block that has no mark of a list. It belongs to an item if it is indented as
// far as the text of that, and further for a quote in the item.
func (o *outline) add(n *node, quotes, indent int) {
	if quotes < o.quotes {
		o.lists = nil
	}
	o.leave(indent - (quotes-o.quotes)*step)
	parent, inside := o.root, quotes
	if len(o.lists) > 0 {
		parent, inside = o.last().item, quotes-o.quotes
	}
	parent = quoted(parent, inside)
	if n.kind != codeNode {
		o.open = nil
	}
	if o.open != nil && len(parent.children) > 0 && parent.children[len(parent.children)-1] == o.open {
		o.open.code += strings.Repeat("\n", o.blank+1) + n.code
		o.blank = 0
		return
	}
	parent.children = append(parent.children, n)
	o.blank = 0
	if n.kind == codeNode {
		o.open = n
	}
}

// leave ends the lists whose text is indented further than a block.
func (o *outline) leave(indent int) {
	for len(o.lists) > 0 && (indent < o.last().indent || o.last().indent <= 0) {
		o.lists = o.lists[:len(o.lists)-1]
	}
}

func (o *outline) last() *openList { return &o.lists[len(o.lists)-1] }

// append adds blocks at the end, outside of any list.
func (o *outline) append(blocks ...*node) {
	o.lists, o.open = nil, nil
	o.root.children = append(o.root.children, blocks...)
}

// table adds a table, or what is in the box that it makes.
func (o *outline) table(content []*node, indent int) {
	o.leave(indent)
	o.open = nil
	if len(o.lists) == 0 {
		o.append(content...)
		return
	}
	o.last().item.children = append(o.last().item.children, content...)
}

// quoted returns the innermost of some quotes at the end of a block.
func quoted(parent *node, quotes int) *node {
	for range quotes {
		if last := len(parent.children) - 1; last < 0 || parent.children[last].kind != quoteNode {
			parent.children = append(parent.children, &node{kind: quoteNode})
		}
		parent = parent.children[len(parent.children)-1]
	}
	return parent
}

// item adds an item to the list that it belongs to, or to a new one.
func (o *outline) item(in *listed, quotes, indent int) *node {
	if quotes != o.quotes {
		o.lists = nil
	}
	for len(o.lists) > 0 && o.last().depth(in, indent) > 0 {
		o.lists = o.lists[:len(o.lists)-1]
	}
	ordered := !in.isBullet() && in.format != noMark
	item := &node{kind: itemNode, number: in.number, ordered: ordered}
	if len(o.lists) > 0 && o.last().depth(in, indent) == 0 {
		last := o.last()
		if last.list.ordered == ordered && (!ordered || in.number == last.item.number+1) {
			last.list.children = append(last.list.children, item)
			last.item, last.level, last.indent, last.from = item, in.level, indent, in.from
			return item
		}
		o.lists = o.lists[:len(o.lists)-1]
	}
	parent := o.root
	if len(o.lists) > 0 {
		parent = o.last().item
	} else {
		parent = quoted(parent, quotes)
		o.quotes = quotes
	}
	list := &node{kind: listNode, ordered: ordered, children: []*node{item}}
	parent.children = append(parent.children, list)
	o.lists = append(o.lists, openList{list, item, in.level, indent, in.from})
	return item
}
