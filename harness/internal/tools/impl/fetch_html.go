package impl

import (
	"io"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const (
	maxTitleRunes = 200
	maxLinkBytes  = 2048
	maxColumnSpan = 20
)

// htmlPage is an HTML document as text.
type htmlPage struct {
	title, text string
	// scripted is set when the document runs JavaScript.
	scripted bool
	notes    []string
}

// htmlText turns a document at address into Markdown of at most about limit bytes.
// Links are absolute. A document that the parser refuses, because it is nested too
// deeply, becomes plain text.
func htmlText(document, address string, limit int) htmlPage {
	base, err := url.Parse(address)
	if err != nil {
		base = &url.URL{}
	}
	w := &htmlWriter{limit: limit, base: base}
	var page htmlPage
	root, err := html.ParseWithOptions(strings.NewReader(document), html.ParseOptionEnableScripting(false))
	if err != nil {
		page = w.flat(document)
		page.notes = append(page.notes, "The page is nested too deeply, so headings, lists and links are not marked.")
	} else {
		page = w.document(root)
	}
	if w.full {
		page.notes = append(page.notes, "The page is too long to read to its end.")
	}
	page.text = w.b.String()
	return page
}

// htmlWriter collects text. Spaces and line breaks wait until more text follows, so
// that there are never too many of them.
type htmlWriter struct {
	b     strings.Builder
	limit int
	full  bool
	base  *url.URL
	// inline makes one line of everything, for a link, a heading or a table cell.
	inline bool
	lines  int
	space  bool
	// spaceBefore is set when the text started with a space.
	spaceBefore bool
	margins     []*margin
	items       map[*html.Node]int
}

// margin is what stands before each line of a list item or a quote.
type margin struct {
	first, rest string
	used        bool
}

func (w *htmlWriter) put(s string) {
	if w.full || s == "" {
		return
	}
	switch {
	case w.b.Len() == 0:
		w.spaceBefore = w.space
		w.margin()
	case w.lines > 0:
		for range w.lines - 1 {
			w.b.WriteByte('\n')
			w.blankMargin()
		}
		w.b.WriteByte('\n')
		w.margin()
	case w.space:
		w.b.WriteByte(' ')
	}
	w.lines, w.space = 0, false
	w.b.WriteString(s)
	w.full = w.b.Len() > w.limit
}

func (w *htmlWriter) margin() {
	for _, m := range w.margins {
		if m.used {
			w.b.WriteString(m.rest)
		} else {
			w.b.WriteString(m.first)
			m.used = true
		}
	}
}

func (w *htmlWriter) blankMargin() {
	for i, m := range w.margins {
		if strings.TrimSpace(m.rest) != "" && m.used {
			for _, outer := range w.margins[:i] {
				w.b.WriteString(outer.rest)
			}
			w.b.WriteString(strings.TrimRight(m.rest, " "))
			return
		}
	}
}

// words adds text whose spaces mean nothing beyond separating words.
func (w *htmlWriter) words(s string) {
	if s == "" {
		return
	}
	if first, _ := utf8.DecodeRuneInString(s); unicode.IsSpace(first) {
		w.space = true
	}
	for i, word := range strings.Fields(s) {
		if i > 0 {
			w.space = true
		}
		w.put(word)
	}
	if last, _ := utf8.DecodeLastRuneInString(s); unicode.IsSpace(last) {
		w.space = true
	}
}

// block starts a new line, or with 2 a new paragraph.
func (w *htmlWriter) block(lines int) {
	if w.inline {
		w.space = true
		return
	}
	if n := len(w.margins); n > 0 && !w.margins[n-1].used {
		lines = 1
	}
	w.lines = max(w.lines, lines)
	w.space = false
}

func (w *htmlWriter) within(m margin, write func()) {
	w.margins = append(w.margins, &m)
	write()
	w.margins = w.margins[:len(w.margins)-1]
}

// line returns the text below n in one line, and whether there are spaces around it.
func (w *htmlWriter) line(n *html.Node) (text string, before, after bool) {
	sub := &htmlWriter{limit: w.limit, base: w.base, inline: true}
	sub.children(n)
	w.full = w.full || sub.full
	text = sub.b.String()
	if text == "" {
		return "", sub.space, sub.space
	}
	return text, sub.spaceBefore, sub.space
}

func (w *htmlWriter) document(root *html.Node) htmlPage {
	page := htmlPage{}
	var refresh string
	var look func(n *html.Node)
	hasBase := false
	look = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "title":
				if page.title == "" {
					page.title = shorten(strings.Join(strings.Fields(rawText(n)), " "), maxTitleRunes)
				}
			case "base":
				href := strings.TrimSpace(attr(n, "href"))
				if hasBase || href == "" || len(href) > maxLinkBytes {
					break
				}
				if target, err := w.base.Parse(href); err == nil {
					w.base, hasBase = target, true
				}
			case "meta":
				if strings.EqualFold(attr(n, "http-equiv"), "refresh") {
					refresh = attr(n, "content")
				}
			case "script":
				page.scripted = page.scripted || runsScript(n)
			case "svg":
				return
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			look(c)
		}
	}
	look(root)
	if match := refreshTarget.FindStringSubmatch(refresh); match != nil {
		if target := w.link(strings.Trim(match[1], `"' `)); target != "" {
			w.put("The page sends its reader on to " + target)
			w.block(2)
		}
	}
	w.children(root)
	return page
}

var refreshTarget = regexp.MustCompile(`(?is)^[\d.\s]*[;,]\s*url\s*=\s*(.+)$`)

func runsScript(n *html.Node) bool {
	kind := strings.ToLower(strings.TrimSpace(attr(n, "type")))
	return kind == "" || kind == "module" || strings.Contains(kind, "javascript") || strings.Contains(kind, "ecmascript")
}

func (w *htmlWriter) children(n *html.Node) {
	for c := n.FirstChild; c != nil && !w.full; c = c.NextSibling {
		w.node(c)
	}
}

func (w *htmlWriter) node(n *html.Node) {
	switch n.Type {
	case html.TextNode:
		w.words(n.Data)
	case html.ElementNode:
		w.element(n)
	case html.DocumentNode:
		w.children(n)
	}
}

func (w *htmlWriter) element(n *html.Node) {
	switch n.Data {
	case "script", "style", "template", "svg", "head", "title":
	case "br":
		if w.inline {
			w.space = true
		} else {
			w.lines, w.space = min(w.lines+1, 2), false
		}
	case "hr":
		w.block(2)
		if !w.inline {
			w.put("---")
		}
		w.block(2)
	case "h1", "h2", "h3", "h4", "h5", "h6":
		text, _, _ := w.line(n)
		w.block(2)
		if text != "" && !w.inline {
			text = strings.Repeat("#", int(n.Data[1]-'0')) + " " + text
		}
		w.put(text)
		w.block(2)
	case "p", "figure":
		w.block(2)
		w.children(n)
		w.block(2)
	case "ul", "ol", "menu", "dir":
		gap := 2
		if len(w.margins) > 0 {
			gap = 1
		}
		w.block(gap)
		w.children(n)
		w.block(gap)
	case "li":
		w.item(n)
	case "dd":
		w.block(1)
		w.within(margin{first: "  ", rest: "  "}, func() { w.children(n) })
		w.block(1)
	case "blockquote":
		w.block(2)
		w.within(margin{first: "> ", rest: "> "}, func() { w.children(n) })
		w.block(2)
	case "pre", "listing", "xmp", "plaintext":
		w.code(n)
	case "code", "kbd", "samp", "tt":
		text, before, after := w.line(n)
		if text != "" && !strings.Contains(text, "`") {
			text = "`" + text + "`"
		}
		w.spaced(text, before, after)
	case "a":
		w.anchor(n)
	case "img":
		if alt := strings.Join(strings.Fields(attr(n, "alt")), " "); alt != "" {
			w.put("[image: " + alt + "]")
		}
	case "iframe", "frame":
		if target := w.link(attr(n, "src")); target != "" {
			w.block(1)
			w.put("[frame](" + target + ")")
			w.block(1)
		}
	case "table":
		w.table(n)
	case "td", "th":
		w.space = true
		w.children(n)
		w.space = true
	default:
		switch {
		case blockElements[n.Data]:
			w.block(1)
			w.children(n)
			w.block(1)
		case strings.Contains(n.Data, "-") || n.Data == "button":
			w.space = true
			w.children(n)
			w.space = true
		default:
			w.children(n)
		}
	}
}

// blockElements start a new line. Elements that are not known are read as a part of
// the line, the way a browser shows them.
var blockElements = map[string]bool{
	"address": true, "article": true, "aside": true, "caption": true, "center": true, "details": true,
	"dialog": true, "div": true, "dl": true, "dt": true, "fieldset": true, "figcaption": true, "footer": true,
	"form": true, "header": true, "hgroup": true, "legend": true, "main": true, "nav": true, "option": true,
	"search": true, "section": true, "summary": true, "textarea": true, "tr": true,
}

func (w *htmlWriter) spaced(text string, before, after bool) {
	w.space = w.space || before
	w.put(text)
	w.space = w.space || after
}

func (w *htmlWriter) item(n *html.Node) {
	mark := "- "
	if list := n.Parent; list != nil && list.Data == "ol" {
		if w.items == nil {
			w.items = map[*html.Node]int{}
		}
		number, started := w.items[list]
		if start, err := strconv.Atoi(attr(list, "start")); !started && err == nil {
			number = start - 1
		}
		number++
		if value, err := strconv.Atoi(attr(n, "value")); err == nil {
			number = value
		}
		w.items[list] = number
		mark = strconv.Itoa(number) + ". "
	}
	w.block(1)
	w.within(margin{first: mark, rest: strings.Repeat(" ", len(mark))}, func() { w.children(n) })
	w.block(1)
}

// anchor writes a link. One around whole blocks, such as a card, keeps its lines and
// gets its address below them.
func (w *htmlWriter) anchor(n *html.Node) {
	target := w.link(attr(n, "href"))
	if target == "" {
		w.children(n)
		return
	}
	if !w.inline && contains(n, linkBreakers) {
		w.block(1)
		w.children(n)
		w.block(1)
		w.put("<" + target + ">")
		w.block(1)
		return
	}
	text, before, after := w.line(n)
	for _, name := range []string{"aria-label", "title"} {
		if text == "" {
			text = strings.Join(strings.Fields(attr(n, name)), " ")
		}
	}
	if text == "" {
		text = "link"
	}
	w.spaced("["+text+"]("+target+")", before, after)
}

// link returns the absolute address of a reference, or nothing when it leads nowhere:
// a place on the same page, a script or data.
func (w *htmlWriter) link(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" || ref[0] == '#' {
		return ""
	}
	target, err := w.base.Parse(ref)
	if err != nil {
		return ""
	}
	switch target.Scheme {
	case "javascript", "data", "blob", "about":
		return ""
	}
	if text := target.String(); len(text) <= maxLinkBytes {
		return text
	}
	return ""
}

func (w *htmlWriter) code(n *html.Node) {
	if w.inline {
		w.space = true
		w.words(rawText(n))
		w.space = true
		return
	}
	text := strings.Trim(rawText(n), "\r\n")
	if strings.TrimSpace(text) == "" {
		return
	}
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	w.block(2)
	for line := range strings.Lines(fence + "\n" + text + "\n" + fence) {
		if line = strings.TrimRight(line, "\r\n"); line == "" {
			w.lines++
			continue
		}
		w.put(line)
		w.lines++
	}
	w.block(2)
}

// table writes a table of data. One that holds tables or code only arranges the page,
// so its cells are read one after another.
func (w *htmlWriter) table(n *html.Node) {
	if w.inline || contains(n, layoutContent) {
		w.block(1)
		w.children(n)
		w.block(1)
		return
	}
	w.block(2)
	w.rows(n)
	w.block(2)
}

func (w *htmlWriter) rows(n *html.Node) {
	for c := n.FirstChild; c != nil && !w.full; c = c.NextSibling {
		switch {
		case c.Type != html.ElementNode:
		case c.Data == "tr":
			w.row(c)
		case c.Data == "caption":
			w.element(c)
		default:
			w.rows(c)
		}
	}
}

func (w *htmlWriter) row(n *html.Node) {
	var cells []string
	heading := false
	for c := n.FirstChild; c != nil && !w.full; c = c.NextSibling {
		if c.Type != html.ElementNode || c.Data != "td" && c.Data != "th" {
			continue
		}
		heading = heading || c.Data == "th" && n.PrevSibling == nil
		text, _, _ := w.line(c)
		cells = append(cells, strings.ReplaceAll(text, "|", `\|`))
		if span, err := strconv.Atoi(attr(c, "colspan")); err == nil {
			for range min(span, maxColumnSpan) - 1 {
				cells = append(cells, "")
			}
		}
	}
	if len(cells) == 0 || strings.Join(cells, "") == "" {
		return
	}
	w.block(1)
	w.put("| " + strings.Join(cells, " | ") + " |")
	w.block(1)
	if heading {
		w.put("|" + strings.Repeat(" --- |", len(cells)))
		w.block(1)
	}
}

var (
	layoutContent = map[string]bool{"table": true, "pre": true}
	linkBreakers  = map[string]bool{
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "p": true, "div": true,
		"ul": true, "ol": true, "table": true, "pre": true, "blockquote": true, "section": true, "article": true,
	}
)

func contains(n *html.Node, names map[string]bool) bool {
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && names[c.Data] || contains(c, names) {
			return true
		}
	}
	return false
}

// rawText returns the text below n with its spaces and lines.
func rawText(n *html.Node) string {
	var b strings.Builder
	var add func(n *html.Node)
	add = func(n *html.Node) {
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			switch {
			case c.Type == html.TextNode:
				b.WriteString(c.Data)
			case c.Type != html.ElementNode:
			case c.Data == "br":
				b.WriteByte('\n')
			case c.Data == "script" || c.Data == "style" || c.Data == "template":
			case blockElements[c.Data] || c.Data == "p" || c.Data == "li":
				newLine(&b)
				add(c)
				newLine(&b)
			default:
				add(c)
			}
		}
	}
	add(n)
	return b.String()
}

func newLine(b *strings.Builder) {
	if s := b.String(); s != "" && s[len(s)-1] != '\n' {
		b.WriteByte('\n')
	}
}

func attr(n *html.Node, name string) string {
	for _, a := range n.Attr {
		if a.Namespace == "" && a.Key == name {
			return a.Val
		}
	}
	return ""
}

func shorten(s string, runes int) string {
	if utf8.RuneCountInString(s) <= runes {
		return s
	}
	return string([]rune(s)[:runes]) + "..."
}

// flat writes the text of a document without looking at how it is nested.
func (w *htmlWriter) flat(document string) htmlPage {
	page := htmlPage{}
	z := html.NewTokenizer(strings.NewReader(document))
	inside := ""
	for !w.full {
		switch z.Next() {
		case html.ErrorToken:
			if z.Err() != io.EOF {
				page.notes = append(page.notes, "The end of the page could not be read.")
			}
			return page
		case html.TextToken:
			switch inside {
			case "script", "style":
			case "title":
				page.title = shorten(strings.Join(strings.Fields(string(z.Text())), " "), maxTitleRunes)
			default:
				w.words(string(z.Text()))
			}
		case html.StartTagToken, html.SelfClosingTagToken:
			name, _ := z.TagName()
			inside = string(name)
			page.scripted = page.scripted || inside == "script"
			if blockElements[inside] || linkBreakers[inside] || inside == "br" || inside == "li" {
				w.block(1)
			}
		case html.EndTagToken:
			name, _ := z.TagName()
			if inside = ""; blockElements[string(name)] || linkBreakers[string(name)] {
				w.block(1)
			}
		}
	}
	return page
}
