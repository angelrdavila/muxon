package docx

import (
	"fmt"
	"strconv"

	"github.com/yuin/goldmark/ast"
	extensions "github.com/yuin/goldmark/extension/ast"
)

const (
	// maxNumber is the last number that Word gives to a list item.
	maxNumber = 32767
	// digitWidth is about how wide a digit is.
	digitWidth = 130
)

// The marks of lists that have no numbers. A task has a box in its text instead.
const (
	bullet = "bullet"
	noMark = "none"
)

func (d *writer) list(n *ast.List, at place) {
	d.settle(at)
	at.mark = nil
	level := min(at.lists, lastLevel)
	last := n.Start + n.ChildCount() - 1
	at.hang = step
	if n.IsOrdered() {
		at.hang += digitWidth * max(len(strconv.Itoa(last))-2, 0)
	}
	at.lists++
	at.indent = min(at.indent+at.hang, maxIndent)
	at.style, at.loose = styleList, !n.IsTight
	numbered := 0
	if n.IsOrdered() && last <= maxNumber {
		numbered = d.define(level, at, fmt.Sprintf(`<w:start w:val="%d"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%%%d%c"/>`, n.Start, level+1, n.Marker))
	}
	number := n.Start
	for item := n.FirstChild(); item != nil; item = item.NextSibling() {
		at.mark = &mark{list: numbered, level: level}
		switch {
		case numbered != 0:
		case n.IsOrdered():
			at.mark.list, at.mark.label = d.unnumbered(noMark, level, at), fmt.Sprintf("%d%c", number, n.Marker)
		case isTask(item):
			at.mark.list = d.unnumbered(noMark, level, at)
		default:
			at.mark.list = d.unnumbered(bullet, level, at)
		}
		number++
		d.blocks(item, at)
		d.settle(at)
	}
}

func isTask(item ast.Node) bool {
	first := item.FirstChild()
	return first != nil && first.FirstChild() != nil && first.FirstChild().Kind() == extensions.KindTaskCheckBox
}

// unnumbered returns the number of a list without numbers.
func (d *writer) unnumbered(kind string, level int, at place) int {
	key := fmt.Sprint(kind, " ", level, " ", at.indent)
	if d.shared[key] == 0 {
		d.shared[key] = d.define(level, at, unnumberedLevel(kind, level))
	}
	return d.shared[key]
}

func unnumberedLevel(kind string, level int) string {
	if kind == noMark {
		return `<w:start w:val="1"/><w:numFmt w:val="none"/><w:suff w:val="nothing"/><w:lvlText w:val=""/>`
	}
	return fmt.Sprintf(`<w:start w:val="1"/><w:numFmt w:val="bullet"/><w:lvlText w:val="%c"/>`, []rune("•◦▪")[level%3])
}

// define adds a list whose level is as given, and returns its number. The other levels are
// for the user, who can indent an item in a word processor. Each list with numbers has a
// definition of its own, because not every word processor starts again with 1 otherwise.
func (d *writer) define(level int, at place, definition string) int {
	fmt.Fprintf(&d.abstractLists, `<w:abstractNum w:abstractNumId="%d"><w:multiLevelType w:val="hybridMultilevel"/>`, d.listCount)
	for i := range lastLevel + 1 {
		mark, left, hang := unnumberedLevel(bullet, i), max(at.indent+(i-level)*step, step), step
		if i == level {
			mark, left, hang = definition, at.indent, at.hang
		}
		fmt.Fprintf(&d.abstractLists, `<w:lvl w:ilvl="%d">%s<w:lvlJc w:val="left"/><w:pPr><w:ind w:left="%d" w:hanging="%d"/></w:pPr><w:rPr><w:rFonts w:ascii="Arial" w:hAnsi="Arial" w:cs="Arial" w:hint="default"/></w:rPr></w:lvl>`, i, mark, left, hang)
	}
	d.abstractLists.WriteString("</w:abstractNum>")
	d.listCount++
	fmt.Fprintf(&d.lists, `<w:num w:numId="%d"><w:abstractNumId w:val="%d"/></w:num>`, d.listCount, d.listCount-1)
	return d.listCount
}
