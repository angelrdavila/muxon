package docx

import (
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark/ast"
	extensions "github.com/yuin/goldmark/extension/ast"
)

const (
	// maxColumns is what Word allows in a table.
	maxColumns = 63
	// minCell and maxCell limit how much the length of a text counts for the width of its
	// column.
	minCell = 5
	maxCell = 50
	// cellPadding is the space beside the text of a cell, on both sides together.
	cellPadding = 200
)

func (d *writer) table(n *extensions.Table, at place) {
	widths := d.columnWidths(n, at.width())
	d.printf(`<w:tbl><w:tblPr><w:tblStyle w:val="%s"/><w:tblW w:w="%d" w:type="dxa"/><w:tblInd w:w="%d" w:type="dxa"/><w:tblLook w:val="0020" w:firstRow="1" w:lastRow="0" w:firstColumn="0" w:lastColumn="0" w:noHBand="1" w:noVBand="1"/></w:tblPr><w:tblGrid>`, styleTable, at.width(), at.indent)
	for _, width := range widths {
		d.printf(`<w:gridCol w:w="%d"/>`, width)
	}
	d.body.WriteString("</w:tblGrid>")
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		d.row(row, widths)
	}
	d.body.WriteString("</w:tbl>")
}

// row writes a row of a table. What does not fit in the columns of Word goes to the last one.
func (d *writer) row(row ast.Node, widths []int) {
	style, properties := styleTableText, `<w:trPr><w:cantSplit/></w:trPr>`
	shade := ""
	if row.Kind() == extensions.KindTableHeader {
		style, properties = styleTableHead, `<w:trPr><w:cantSplit/><w:tblHeader/></w:trPr>`
		shade = `<w:shd w:val="clear" w:color="auto" w:fill="EEF0F3"/>`
	}
	d.body.WriteString("<w:tr>" + properties)
	cell := row.FirstChild()
	for i, width := range widths {
		d.printf(`<w:tc><w:tcPr><w:tcW w:w="%d" w:type="dxa"/>%s</w:tcPr>`, width, shade)
		d.paragraph(style, place{room: width - cellPadding, align: alignment(cell)}, func() {
			for ; cell != nil; cell = cell.NextSibling() {
				d.inlines(cell, look{})
				if i < len(widths)-1 {
					cell = cell.NextSibling()
					return
				}
				d.write(" ", look{})
			}
		})
		d.body.WriteString("</w:tc>")
	}
	d.body.WriteString("</w:tr>")
}

func alignment(cell ast.Node) string {
	if cell, ok := cell.(*extensions.TableCell); ok && cell.Alignment != extensions.AlignNone {
		return cell.Alignment.String()
	}
	return ""
}

// columnWidths divides a width by how much text the columns have. A word processor then
// still makes room for a long word.
func (d *writer) columnWidths(n *extensions.Table, width int) []int {
	var lengths []int
	for row := n.FirstChild(); row != nil; row = row.NextSibling() {
		i := 0
		for cell := row.FirstChild(); cell != nil && i < maxColumns; cell = cell.NextSibling() {
			if i == len(lengths) {
				lengths = append(lengths, minCell)
			}
			length := utf8.RuneCountInString(strings.TrimSpace(d.plain(cell)))
			lengths[i] = min(max(lengths[i], length), maxCell)
			i++
		}
	}
	all := 0
	for _, length := range lengths {
		all += length
	}
	widths := make([]int, len(lengths))
	for i, length := range lengths {
		widths[i] = width * length / all
	}
	return widths
}
