package index

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"sort"
	"strconv"
	"strings"
)

const (
	// outlineShare is the part of the space that the outline may take when the whole map does
	// not fit. What it leaves goes to the symbols, and the other way round.
	outlineShare = 0.25
	// firstSymbols is how many symbols of a file are shown before the next file gets a line.
	firstSymbols = 8

	outlineTitle = "Folders, with the names or the number of their text files:\n"
	symbolsTitle = "Most relevant files:\n"
	// footerBytes is room for the footer with its two numbers.
	footerBytes = 160
)

// Under returns the part of the map that is the file or folder rel. The ranks still come from
// the whole workspace.
func (m *Map) Under(rel string) *Map {
	rel = path.Clean(strings.ReplaceAll(rel, `\`, "/"))
	if rel == "." {
		return m
	}
	part := &Map{goal: m.goal}
	for _, f := range m.files {
		if f.path == rel || strings.HasPrefix(f.path, rel+"/") {
			part.files = append(part.files, f)
		}
	}
	return part
}

// Empty reports whether the map has no files.
func (m *Map) Empty() bool { return m == nil || len(m.files) == 0 }

// Render returns the map in whole lines and at most maxBytes, the most relevant files first.
// A file has one line with its path and its symbols as name:line. When not everything fits,
// the text starts with an outline of all folders, has the best symbols of the best files and
// ends by saying what was left out.
func (m *Map) Render(maxBytes int) string {
	if m.Empty() || maxBytes <= 0 {
		return ""
	}
	if m.renderedFor != maxBytes {
		m.renderedFor, m.rendered = maxBytes, m.render(maxBytes)
	}
	return m.rendered
}

func (m *Map) render(maxBytes int) string {
	if whole, ok := m.whole(maxBytes); ok {
		return whole
	}
	room := maxBytes - len(outlineTitle) - len(symbolsTitle) - footerBytes
	if room <= 0 {
		return ""
	}
	tree := newTree(m.files)
	outline := tree.outline(int(float64(room) * outlineShare))
	symbols, shown := m.symbolLines(room - len(outline))
	outline = tree.outline(room - len(symbols))

	var b strings.Builder
	if outline != "" {
		b.WriteString(outlineTitle + outline)
	}
	if symbols != "" {
		b.WriteString(symbolsTitle + symbols)
	}
	fmt.Fprintf(&b, "Not everything fits: %d of %d files have a line above. For the others, call repo-map with a path, list or search.\n", shown, len(m.files))
	return b.String()
}

// whole returns the map with every symbol, if that fits.
func (m *Map) whole(maxBytes int) (string, bool) {
	var b strings.Builder
	for _, f := range m.files {
		b.WriteString(f.line(f.symbols))
		if b.Len() > maxBytes {
			return "", false
		}
	}
	return b.String(), true
}

// symbolLines returns the lines of as many files as fit, and how many those are. If every
// file fits with its first symbols, the best ones get more.
func (m *Map) symbolLines(room int) (text string, shown int) {
	var lines []string
	for _, f := range m.files {
		line := m.fittingLine(f, firstSymbols, room)
		if line == "" {
			break
		}
		lines = append(lines, line)
		room -= len(line)
	}
	if len(lines) == len(m.files) {
		for i, f := range m.files {
			line := m.fittingLine(f, len(f.symbols), room+len(lines[i]))
			room += len(lines[i]) - len(line)
			lines[i] = line
		}
	}
	return strings.Join(lines, ""), len(lines)
}

// fittingLine returns the line of f with at most limit symbols and room bytes, or "" if not
// even one symbol fits.
func (m *Map) fittingLine(f *mapFile, limit, room int) string {
	best := m.bestFirst(f)
	limit = min(limit, len(best))
	if line := f.line(best[:limit]); len(line) <= room {
		return line
	}
	n := sort.Search(limit, func(n int) bool { return len(f.line(best[:n])) > room }) - 1
	if n < 1 {
		return ""
	}
	return f.line(best[:n])
}

// bestFirst returns the symbols of f, first those that match the goal and then those that
// other files use most.
func (m *Map) bestFirst(f *mapFile) []mapSymbol {
	type ranked struct {
		mapSymbol
		matches float64
	}
	lookup := m.goal.lookup()
	all := make([]ranked, len(f.symbols))
	for i, s := range f.symbols {
		h := make(hits, m.goal.size())
		lookup.addName(h, s.Name)
		all[i] = ranked{s, m.goal.score(h)}
	}
	slices.SortStableFunc(all, func(a, b ranked) int {
		return cmp.Or(cmp.Compare(b.matches, a.matches), cmp.Compare(b.rank, a.rank))
	})
	best := make([]mapSymbol, len(all))
	for i, s := range all {
		best[i] = s.mapSymbol
	}
	return best
}

// line returns the path of f and the given symbols of it, in the order of their lines.
func (f *mapFile) line(symbols []mapSymbol) string {
	var b strings.Builder
	b.WriteString(f.path)
	if len(f.symbols) > 0 {
		b.WriteByte(':')
	}
	for _, s := range slices.SortedFunc(slices.Values(symbols), func(a, b mapSymbol) int { return cmp.Compare(a.Line, b.Line) }) {
		b.WriteString(" " + s.Name + ":" + strconv.Itoa(s.Line))
	}
	if more := len(f.symbols) - len(symbols); more > 0 {
		fmt.Fprintf(&b, " +%d more", more)
	}
	b.WriteByte('\n')
	return b.String()
}
