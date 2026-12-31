package docx

import (
	"cmp"
	"fmt"
	"strings"
)

// render returns blocks as Markdown.
func render(blocks []*node) string {
	text := join(blocks, "\n\n")
	if text == "" {
		return ""
	}
	return text + "\n"
}

// join returns blocks with something between them.
func join(blocks []*node, between string) string {
	var out []string
	other := false
	for i, n := range blocks {
		// A list right after one of its kind is a list of its own only with another mark.
		other = i > 0 && !other && n.kind == listNode && blocks[i-1].kind == listNode && blocks[i-1].ordered == n.ordered
		if text := n.markdown(other); text != "" {
			out = append(out, text)
		}
	}
	return strings.Join(out, between)
}

// markdown returns a block. other asks for the other mark that a list can have.
func (n *node) markdown(other bool) string {
	switch n.kind {
	case paragraphNode:
		return n.labeled(n.line.markdown(inText))
	case headingNode:
		return strings.Repeat("#", n.level) + " " + n.labeled(n.line.markdown(inHeading))
	case codeNode:
		fence := strings.Repeat("`", max(longest(n.code, '`')+1, 3))
		return fence + "\n" + n.code + "\n" + fence
	case ruleNode:
		return "---"
	case quoteNode:
		return indented(join(n.children, "\n\n"), "> ", "> ")
	case listNode:
		return n.list(other)
	case tableNode:
		return n.table()
	}
	return join(n.children, "\n\n")
}

func (n *node) labeled(text string) string {
	if n.label == "" {
		return text
	}
	return strings.TrimSpace(plainMarkdown(n.label) + " " + text)
}

// longest returns the length of the longest run of a character.
func longest(text string, character rune) int {
	most, count := 0, 0
	for _, r := range text {
		if r != character {
			count = 0
			continue
		}
		count++
		most = max(most, count)
	}
	return most
}

// indented puts something in front of the first line and of the others.
func indented(text, first, others string) string {
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		prefix := others
		if i == 0 {
			prefix = first
		}
		if line == "" && i > 0 {
			prefix = strings.TrimRight(prefix, " ")
		}
		lines[i] = prefix + line
	}
	return strings.Join(lines, "\n")
}

func (n *node) list(other bool) string {
	between := "\n"
	if n.isLoose() {
		between = "\n\n"
	}
	items := make([]string, len(n.children))
	for i, item := range n.children {
		mark := "- "
		switch {
		case n.ordered && other:
			mark = fmt.Sprintf("%d) ", item.number)
		case n.ordered:
			mark = fmt.Sprintf("%d. ", item.number)
		case other:
			mark = "* "
		}
		items[i] = indented(item.task+join(item.children, between), mark, strings.Repeat(" ", len(mark)))
	}
	return strings.Join(items, between)
}

// isLoose reports whether the list needs empty lines in it.
func (n *node) isLoose() bool {
	for _, item := range n.children {
		for i, child := range item.children {
			if i > 0 && !child.followsText() || child.kind == listNode && child.isLoose() {
				return true
			}
		}
	}
	return false
}

// followsText reports whether Markdown sees a block right below a line of text. It takes a
// list for more of the text if that starts with an empty item or not with 1.
func (n *node) followsText() bool {
	return n.kind == listNode && (!n.ordered || n.children[0].number == 1) && len(n.children[0].children) > 0
}

func (n *node) table() string {
	marks := n.alignments()
	var out strings.Builder
	for i, row := range n.rows {
		out.WriteString("|")
		column := 0
		for j, cell := range row {
			if i == 0 && len(cell.children) == 1 {
				cell.children[0].line.unbold()
			}
			out.WriteString(" " + cell.flat("<br>") + " |")
			column += 1 + cell.covered
			if i == 0 || j < len(row)-1 {
				out.WriteString(strings.Repeat("  |", cell.covered))
			}
		}
		if i == 0 {
			out.WriteString(strings.Repeat("  |", len(marks)-column) + "\n|" + strings.Join(marks, "|") + "|")
		}
		if i < len(n.rows)-1 {
			out.WriteString("\n")
		}
	}
	return out.String()
}

// alignments returns the mark for each column. The cells of a column that have text have to
// agree on one.
func (n *node) alignments() []string {
	const none = " --- "
	var marks []string
	for _, row := range n.rows {
		column := 0
		for _, cell := range row {
			for len(marks) <= column+cell.covered {
				marks = append(marks, "")
			}
			if len(cell.children) > 0 {
				mark := none
				switch cell.children[0].align {
				case "left", "start":
					mark = " :-- "
				case "center":
					mark = " :-: "
				case "right", "end":
					mark = " --: "
				}
				if marks[column] != "" && marks[column] != mark {
					mark = none
				}
				marks[column] = mark
			}
			column += 1 + cell.covered
		}
	}
	for i := range marks {
		marks[i] = cmp.Or(marks[i], none)
	}
	return marks
}

// flat returns the text of blocks in one line, for a cell of a table.
func (n *node) flat(between string) string {
	var out []string
	add := func(text string) {
		if text != "" {
			out = append(out, text)
		}
	}
	switch n.kind {
	case paragraphNode, headingNode:
		add(n.labeled(n.line.markdown(inCell)))
	case codeNode:
		for text := range strings.SplitSeq(n.code, "\n") {
			if strings.TrimSpace(text) != "" {
				add(codeSpan(strings.TrimRight(text, blanks), inCell))
			}
		}
	case itemNode:
		for i, child := range n.children {
			text := child.flat(between)
			if i == 0 {
				text = n.flatMark() + text
			}
			add(text)
		}
	case tableNode:
		for _, row := range n.rows {
			cells := make([]string, len(row))
			for i, cell := range row {
				cells[i] = cell.flat(" ")
			}
			add(strings.TrimSpace(strings.Join(cells, ` \| `)))
		}
	default:
		for _, child := range n.children {
			add(child.flat(between))
		}
	}
	return strings.Join(out, between)
}

func (n *node) flatMark() string {
	switch {
	case n.ordered:
		return fmt.Sprintf("%d. ", n.number)
	case n.task == boxOf(string(unchecked)):
		return string(unchecked) + " "
	case n.task != "":
		return string(checked) + " "
	}
	return "• "
}
