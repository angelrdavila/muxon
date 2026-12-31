package docx

import (
	"cmp"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// setting is where a line of Markdown stands, which decides what has to be escaped.
type setting int

const (
	inText setting = iota
	inHeading
	inCell
)

// rank says which of two spans with the same ends is outside.
type rank int

const (
	linkRank rank = iota
	strikeRank
	boldRank
	italicRank
	codeRank
)

// span is a piece of text with a mark at both ends.
type span struct {
	start, end int
	rank       rank
	link       string
	// inWord is whether an end is between two letters.
	inWord bool
}

func (s span) contains(other span) bool { return s.start <= other.start && other.end <= s.end }

// layout finds where the marks of Markdown can stand. A mark counts for Markdown only at
// some places: "**zorp. **quux" is not bold. So a span may get shorter, down to nothing, but
// the text always stays as it is.
type layout struct {
	line *line
	text string
	// links and codes are in order, and none of them overlap. set are the other spans, in
	// order for each rank.
	links, codes []span
	set          map[rank][]span
	// starts and ends are the spans of set by where they start and end.
	starts, ends map[int][]span
}

// markdown returns the text with its look as Markdown.
func (l *line) markdown(where setting) string {
	if l.isEmpty() {
		return ""
	}
	if where == inHeading {
		l.unbold()
	}
	y := &layout{line: l, text: l.text.String(), set: map[rank][]span{}, starts: map[int][]span{}, ends: map[int][]span{}}
	y.findLinks()
	y.findCode()
	y.find(strikeRank, func(l look) bool { return l.strike })
	y.find(boldRank, func(l look) bool { return l.bold })
	y.find(italicRank, func(l look) bool { return l.italic })
	return y.write(where)
}

// unbold makes a text plain that is bold as a whole, for a place that is bold anyway.
func (l *line) unbold() {
	bold := true
	l.each(func(start, end int, look look) {
		bold = bold && (look.bold || strings.TrimSpace(l.text.String()[start:end]) == "")
	})
	if bold {
		for i := range l.parts {
			l.parts[i].look.bold = false
		}
	}
}

// narrow returns a span without the space at its ends.
func (y *layout) narrow(s span) (span, bool) {
	text := y.text[s.start:s.end]
	s.end = s.start + len(strings.TrimRightFunc(text, unicode.IsSpace))
	s.start = min(s.start+len(text)-len(strings.TrimLeftFunc(text, unicode.IsSpace)), s.end)
	return s, s.start < s.end
}

func (y *layout) findLinks() {
	var open span
	end := func() {
		if s, ok := y.narrow(open); ok && s.link != "" {
			y.links = append(y.links, s)
		}
	}
	y.line.each(func(start, stop int, look look) {
		if look.link == open.link && open.end == start {
			open.end = stop
			return
		}
		end()
		open = span{start: start, end: stop, rank: linkRank, link: look.link}
	})
	end()
}

// findCode finds the code. It ends at a line break and at the end of a link.
func (y *layout) findCode() {
	var open span
	end := func() {
		start := open.start
		for text := range strings.SplitSeq(y.text[open.start:open.end], "\n") {
			if s, ok := y.narrow(span{start: start, end: start + len(text), rank: codeRank}); ok && !y.isMisread(s) {
				y.codes = append(y.codes, s)
			}
			start += len(text) + 1
		}
		open = span{}
	}
	y.line.each(func(start, stop int, look look) {
		if !look.code {
			return
		}
		if open.end != start || open.link != look.link {
			end()
			open = span{start: start, link: look.link}
		}
		open.end = stop
	})
	end()
}

// isMisread reports whether Markdown would not see that a text is code: an address goes
// before code in "zorp`@quux.example`", and so does the target of a link in "[`]:`]". Such
// code can't be escaped, so it is shown as text.
func (y *layout) isMisread(code span) bool {
	text := y.text[code.start:code.end]
	if strings.Contains(text, "]:") {
		link, ok := around(y.links, code.start+1)
		return ok && link.contains(code)
	}
	if !strings.Contains(text, "@") || y.before(code.start) == space {
		return false
	}
	previous, _ := utf8.DecodeLastRuneInString(y.text[:code.start])
	return !strings.ContainsRune(`([,;:"`, previous)
}

// find finds the spans of one look. Space between two of them does not divide them.
func (y *layout) find(rank rank, has func(look) bool) {
	open, blank := span{}, false
	end := func() {
		if s, ok := y.narrow(open); ok {
			y.fit(s)
		}
	}
	y.line.each(func(start, stop int, look look) {
		switch {
		case has(look) && (blank || open.end == start) && open.end > 0:
			open.end, blank = stop, false
		case has(look):
			end()
			open, blank = span{start: start, end: stop, rank: rank}, false
		default:
			blank = (blank || open.end == start) && strings.TrimSpace(y.text[start:stop]) == ""
		}
	})
	end()
}

// fit sets a span in as many pieces as the other spans need, because spans can't overlap in
// part.
func (y *layout) fit(s span) {
	cuts := []int{s.start, s.end}
	for _, spans := range [][]span{y.links, y.set[strikeRank], y.set[boldRank]} {
		if other, ok := around(spans, s.start); ok && other.end < s.end {
			cuts = append(cuts, other.end)
		}
		if other, ok := around(spans, s.end); ok && other.start > s.start {
			cuts = append(cuts, other.start)
		}
	}
	slices.Sort(cuts)
	for i := range len(cuts) - 1 {
		if piece, ok := y.narrow(span{start: cuts[i], end: cuts[i+1], rank: s.rank}); ok {
			y.shrink(piece)
		}
	}
}

// around returns the span that has a position inside it, not at its ends.
func around(spans []span, position int) (span, bool) {
	i, _ := slices.BinarySearchFunc(spans, position, func(s span, position int) int { return cmp.Compare(s.end, position+1) })
	if i < len(spans) && spans[i].start < position {
		return spans[i], true
	}
	return span{}, false
}

// at returns the span that starts, or the one that ends, at a position.
func at(spans []span, position int, edge func(span) int) (span, bool) {
	i, ok := slices.BinarySearchFunc(spans, position, func(s span, position int) int { return cmp.Compare(edge(s), position) })
	if !ok {
		return span{}, false
	}
	return spans[i], true
}

func startOf(s span) int { return s.start }
func endOf(s span) int   { return s.end }

// shrink moves the ends of a span to where marks can stand, and keeps the span if any text is
// left.
func (y *layout) shrink(s span) {
	first, last := s.start, s.end
	for ; s.start < s.end; s.start = y.next(s.start) {
		if ok, inWord := y.stands(s, true, s.start == first); ok {
			s.inWord = inWord
			break
		}
	}
	for ; s.start < s.end; s.end = y.previous(s.end) {
		if ok, inWord := y.stands(s, false, s.end == last); ok {
			s.inWord = s.inWord || inWord
			break
		}
	}
	if s.start >= s.end {
		return
	}
	y.set[s.rank] = append(y.set[s.rank], s)
	y.starts[s.start] = append(y.starts[s.start], s)
	y.ends[s.end] = append(y.ends[s.end], s)
}

func (y *layout) next(position int) int {
	_, size := utf8.DecodeRuneInString(y.text[position:])
	return position + max(size, 1)
}

func (y *layout) previous(position int) int {
	_, size := utf8.DecodeLastRuneInString(y.text[:position])
	return position - max(size, 1)
}

// divides reports whether an end of a span is inside code, or inside a span that does not
// have the whole of it.
func (y *layout) divides(position int, s span) bool {
	if _, ok := around(y.codes, position); ok {
		return true
	}
	for _, spans := range [][]span{y.links, y.set[strikeRank], y.set[boldRank]} {
		if other, ok := around(spans, position); ok && !other.contains(s) {
			return true
		}
	}
	return false
}

// kind is what a character is for the marks beside it.
type kind int

const (
	letter kind = iota
	space
	punctuation
	// unsure is a symbol, which only some programs take for punctuation.
	unsure
)

func kindOf(r rune) kind {
	switch {
	case unicode.IsSpace(r):
		return space
	case r < utf8.RuneSelf && (unicode.IsPunct(r) || unicode.IsSymbol(r)), unicode.IsPunct(r):
		return punctuation
	case unicode.IsSymbol(r):
		return unsure
	}
	return letter
}

func (y *layout) before(position int) kind {
	if position <= y.line.from {
		return space
	}
	r, _ := utf8.DecodeLastRuneInString(y.text[:position])
	return kindOf(r)
}

func (y *layout) after(position int) kind {
	if position >= y.line.to {
		return space
	}
	r, _ := utf8.DecodeRuneInString(y.text[position:])
	return kindOf(r)
}

func isEdge(k kind) bool { return k == space || k == punctuation }

// stands reports whether the mark at the start or at the end of a span counts there, and
// whether that is in a word. It may be in a word only at a real end of the look, and only
// without other marks, which together have more than one meaning there.
func (y *layout) stands(s span, start, real bool) (ok, inWord bool) {
	p, inside, outside, own, other := s.end, y.before(s.end), y.after(s.end), endOf, startOf
	if start {
		p, inside, outside, own, other = s.start, y.after(s.start), y.before(s.start), startOf, endOf
	}
	if inside == space || y.divides(p, s) || y.meets(p, s, start) {
		return false, false
	}
	alone := len(y.starts[s.start]) == 0 && len(y.ends[s.end]) == 0
	link, isLink := at(y.links, p, own)
	if isLink && link.contains(s) || y.isMark(p, other) || isEdge(outside) {
		return alone || !s.inWord, false
	}
	_, isCode := at(y.codes, p, own)
	inWord = real && alone && !isLink && !isCode && inside == letter
	return inWord, inWord
}

// isMark reports whether a link or code has one of its ends at a position.
func (y *layout) isMark(position int, edge func(span) int) bool {
	_, isLink := at(y.links, position, edge)
	_, isCode := at(y.codes, position, edge)
	return isLink || isCode
}

// meets reports whether the mark of a span would touch that of a span that ends where this
// one starts, or starts where this one ends. The mark of a link between them keeps them
// apart. A ~ before ~~ is as bad, even if it is escaped.
func (y *layout) meets(position int, s span, start bool) bool {
	if s.rank == strikeRank && strings.HasSuffix(y.text[y.line.from:position], "~") {
		return true
	}
	others, edge := y.starts[position], startOf
	if start {
		others, edge = y.ends[position], endOf
	}
	link, isLink := at(y.links, position, edge)
	return slices.ContainsFunc(others, func(other span) bool { return !isLink || !link.contains(other) })
}

// marks returns what stands before and after a span.
func (s span) marks() (before, after string) {
	switch s.rank {
	case linkRank:
		return "[", "](" + destination(s.link) + ")"
	case strikeRank:
		return "~~", "~~"
	case boldRank:
		return "**", "**"
	case italicRank:
		if s.inWord {
			return "*", "*"
		}
		return "_", "_"
	}
	return "", ""
}

// destination returns an address for the parentheses of a link.
func destination(address string) string {
	address = strings.ReplaceAll(address, "|", "%7C")
	open := 0
	for _, r := range address {
		switch r {
		case '(':
			open++
		case ')':
			open--
		}
		if open < 0 {
			break
		}
	}
	if open != 0 {
		address = strings.NewReplacer("(", "%28", ")", "%29").Replace(address)
	}
	var out strings.Builder
	for i := range len(address) {
		if address[i] == '&' {
			if found := entity.FindString(address[i:]); found != "" {
				out.WriteString("&amp;")
				continue
			}
		}
		out.WriteByte(address[i])
	}
	return out.String()
}

// addressSign is what Markdown knows an address by that is not in a link.
var addressSign = regexp.MustCompile(`@|://|(?i:www)\.`)

// brokenAddresses returns the positions to escape in addresses that have a mark in them,
// because Markdown would take the mark for a part of the address.
func (y *layout) brokenAddresses(all []span) map[int]bool {
	var edges []int
	for _, s := range all {
		edges = append(edges, s.start, s.end)
	}
	slices.Sort(edges)
	positions := map[int]bool{}
	done := y.line.from
	for _, edge := range edges {
		if edge < done || y.before(edge) == space || y.after(edge) == space {
			continue
		}
		start := done + 1 + strings.LastIndexFunc(y.text[done:edge], unicode.IsSpace)
		done = y.line.to
		if length := strings.IndexFunc(y.text[edge:y.line.to], unicode.IsSpace); length >= 0 {
			done = edge + length
		}
		for _, sign := range addressSign.FindAllStringIndex(y.text[start:done], -1) {
			at := start + sign[0]
			if y.text[start+sign[1]-1] == '.' {
				at = start + sign[1] - 1
			}
			positions[at] = true
		}
	}
	return positions
}

func (y *layout) write(where setting) string {
	all := slices.Concat(y.links, y.codes, y.set[strikeRank], y.set[boldRank], y.set[italicRank])
	slices.SortFunc(all, func(a, b span) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(b.end, a.end), cmp.Compare(a.rank, b.rank))
	})
	w := &escaper{where: where, lineStart: where == inText, broken: y.brokenAddresses(all)}
	position := y.line.from
	var open []span
	italic := false
	write := func(to int) {
		_, w.beforeLink = at(y.links, to, startOf)
		w.write(y.text[position:to], position, italic)
		position = to
	}
	closeTo := func(to int) {
		for len(open) > 0 && open[len(open)-1].end <= to {
			last := open[len(open)-1]
			write(last.end)
			_, mark := last.marks()
			w.mark(mark)
			italic = italic && last.rank != italicRank
			open = open[:len(open)-1]
		}
	}
	for _, s := range all {
		closeTo(s.start)
		write(s.start)
		if s.rank == codeRank {
			w.code(y.text[s.start:s.end])
			position = s.end
			continue
		}
		mark, _ := s.marks()
		w.mark(mark)
		italic = italic || s.rank == italicRank
		open = append(open, s)
	}
	closeTo(y.line.to)
	write(y.line.to)
	return w.out.String()
}
