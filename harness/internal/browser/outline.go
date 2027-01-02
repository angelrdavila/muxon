package browser

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chromedp/cdproto/accessibility"
	"github.com/chromedp/cdproto/cdp"
	jsonv2 "github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

const (
	// maxPart is how much of a text is on one line. A longer text gets several lines.
	maxPart = 1000
	// maxOptions is how many bytes the options of a list take on its line.
	maxOptions = 600
)

// document is what was read of a page or of a frame in it.
type document struct {
	frame   cdp.FrameID
	loader  cdp.LoaderID
	session target.SessionID
	world   runtime.ExecutionContextID
	url     string
	nodes   []*accessibility.Node
	// parent shows this document in its element owner. The page itself has none.
	parent *document
	owner  cdp.BackendNodeID
	// holder is the session of parent.
	holder target.SessionID
	// frames are the documents that elements of this one show.
	frames map[cdp.BackendNodeID]*document
	// listening are the elements that react to a click or a key, and pointed the ones
	// that show the hand of a link.
	listening, pointed map[cdp.BackendNodeID]bool
	// secret is set when the document shows the value of a secret.
	secret bool
	// err says why the document could not be read.
	err error
}

// key names a part of a page for as long as its document lives.
type key struct {
	loader cdp.LoaderID
	node   cdp.BackendNodeID
	part   int
}

// line is a line of the outline with what is below it. One without a role only holds
// lines together and is not shown.
type line struct {
	key    key
	doc    *document
	parent *line
	kids   []*line

	role, name string
	// value is the content of a field. It counts when filled is set.
	value  string
	filled bool
	states []string
	// options are the texts that a list offers.
	options []string
	// cells are the texts of a row without anything else.
	cells []string
	note  string

	usable, disabled bool
	// apart is set for a text that is not on one line of the page with the text beside it.
	apart bool
}

// Roles that the browser reports, in the spelling of the browser. A role that is on no
// list is shown with its name and what is below it.
var (
	noise = set("InlineTextBox", "ListMarker", "MenuListPopup", "separator")
	// inline roles only format a text.
	inline = set("strong", "emphasis", "code", "mark", "subscript", "superscript", "insertion", "Abbr", "time")
	// plain roles say nothing about their content.
	plain = set("generic", "none", "presentation", "paragraph", "RootWebArea", "LabelText", "group", "Pre",
		"LayoutTable", "LayoutTableRow", "LayoutTableCell")
	// named roles take their name from their content, which is then not repeated.
	named = set("link", "button", "heading", "cell", "gridcell", "columnheader", "rowheader", "option", "menuitem",
		"menuitemcheckbox", "menuitemradio", "tab", "treeitem", "checkbox", "radio", "switch", "listitem", "term",
		"DisclosureTriangle", "tooltip", clickable)
	cellRoles = set("cell", "gridcell", "columnheader", "rowheader")
	// opaque roles show something that is no text.
	opaque    = set("Canvas", "EmbeddedObject", "PluginObject")
	shortRole = map[string]string{"StaticText": text, "Iframe": "frame", "DisclosureTriangle": "disclosure"}
)

const (
	text      = "text"
	clickable = "clickable"
)

func set(names ...string) map[string]bool {
	s := make(map[string]bool, len(names))
	for _, name := range names {
		s[name] = true
	}
	return s
}

func unmarshal(raw jsonv2.Value, into any) error {
	return jsonv2.Unmarshal(raw, into, chromedp.DefaultUnmarshalOptions)
}

// composer turns the accessibility tree of a document into lines.
type composer struct {
	doc   *document
	nodes map[accessibility.NodeID]*accessibility.Node
}

// compose returns the lines of a document and of the frames in it.
func compose(doc *document) *line {
	c := &composer{doc: doc, nodes: make(map[accessibility.NodeID]*accessibility.Node, len(doc.nodes))}
	root := &line{doc: doc}
	for _, n := range doc.nodes {
		c.nodes[n.NodeID] = n
	}
	for _, n := range doc.nodes {
		if n.ParentID == "" {
			root.kids = append(root.kids, c.lines(n)...)
		}
	}
	root.kids = join(root.kids)
	root.adopt()
	return root
}

func (l *line) adopt() {
	for _, kid := range l.kids {
		kid.parent = l
		kid.adopt()
	}
}

// lines returns what is shown for a node and what is below it.
func (c *composer) lines(n *accessibility.Node) []*line {
	role, name := word(n.Role), c.word(n.Name)
	if noise[role] {
		return nil
	}
	l := &line{key: key{loader: c.doc.loader, node: n.BackendDOMNodeID}, doc: c.doc, role: role, name: name}
	switch {
	case role == "StaticText", role == "LineBreak":
		l.role = text
		return []*line{l}
	case role == "Iframe" && !n.Ignored:
		c.frame(l)
		return []*line{l}
	}
	if role == "RootWebArea" || strings.HasPrefix(role, "LayoutTable") {
		l.name = ""
	}
	c.describe(l, n)
	if !l.filled || !isEditable(n.Properties) {
		l.kids = c.below(n)
	}
	c.click(l, n)
	if (n.Ignored || inline[l.role]) && !l.usable {
		return l.kids
	}
	l.kids = join(l.kids)
	return l.fold()
}

func (c *composer) below(n *accessibility.Node) []*line {
	var kids []*line
	for _, id := range n.ChildIDs {
		if kid := c.nodes[id]; kid != nil {
			kids = append(kids, c.lines(kid)...)
		}
	}
	return kids
}

// frame adds the document that a frame shows.
func (c *composer) frame(l *line) {
	doc := c.doc.frames[l.key.node]
	if doc == nil || doc.err != nil {
		l.note = "its content can't be read"
	} else {
		l.kids = compose(doc).kids
	}
	if doc != nil && isWeb(doc.url) {
		l.states = append(l.states, "from "+quoteURL(doc.url))
	}
}

// describe takes in the value and the states of a node.
func (c *composer) describe(l *line, n *accessibility.Node) {
	properties := map[accessibility.PropertyName]string{}
	for _, p := range n.Properties {
		properties[p.Name] = word(p.Value)
	}
	if l.name == "" {
		l.name = c.word(n.Description)
	}
	l.disabled = properties["disabled"] == "true"
	editable := properties["editable"] != ""
	if editable && n.Value != nil && plain[l.role] {
		l.role = "textbox"
	}
	if n.Value != nil && !plain[l.role] {
		l.value, l.filled = c.word(n.Value), true
	}
	l.usable = !plain[l.role] && (l.disabled || properties["focusable"] == "true")
	l.states = append(l.states, states(l.role, properties)...)
	if level := properties["level"]; level != "" && l.role == "heading" {
		l.states = append(l.states, "(level "+level+")")
	}
	if l.role == "combobox" {
		c.offer(l, n)
	}
}

func isEditable(properties []*accessibility.Property) bool {
	return slices.ContainsFunc(properties, func(p *accessibility.Property) bool { return p.Name == "editable" })
}

// states returns what is special about an element, in the words of the outline.
func states(role string, properties map[accessibility.PropertyName]string) []string {
	var found []string
	for _, s := range []struct{ property, value, shown string }{
		{"disabled", "true", "disabled"},
		{"checked", "true", "checked"},
		{"checked", "mixed", "partly checked"},
		{"checked", "false", "not checked"},
		{"pressed", "true", "pressed"},
		{"pressed", "mixed", "partly pressed"},
		{"selected", "true", "selected"},
		{"expanded", "true", "expanded"},
		{"expanded", "false", "collapsed"},
		{"required", "true", "required"},
		{"readonly", "true", "read-only"},
		{"busy", "true", "busy"},
		{"modal", "true", "modal"},
	} {
		if properties[accessibility.PropertyName(s.property)] == s.value {
			found = append(found, s.shown)
		}
	}
	if invalid := properties["invalid"]; invalid != "" && invalid != "false" {
		found = append(found, "invalid")
	}
	if properties["focused"] == "true" && !plain[role] {
		found = append(found, "focused")
	}
	return found
}

// offer lists the options of a closed list, which are not shown on the page.
func (c *composer) offer(l *line, n *accessibility.Node) {
	for _, id := range n.ChildIDs {
		menu := c.nodes[id]
		if menu == nil || word(menu.Role) != "MenuListPopup" {
			continue
		}
		l.filled = true
		c.walk(menu, func(option *accessibility.Node) {
			if word(option.Role) == "option" {
				l.options = append(l.options, c.word(option.Name))
			}
		})
	}
}

func (c *composer) walk(n *accessibility.Node, visit func(*accessibility.Node)) {
	visit(n)
	for _, id := range n.ChildIDs {
		if kid := c.nodes[id]; kid != nil {
			c.walk(kid, visit)
		}
	}
}

// click makes an element usable that is no control but reacts to a click. An element that
// holds controls may only listen for them, unless it shows the hand of a link.
func (c *composer) click(l *line, n *accessibility.Node) {
	node := n.BackendDOMNodeID
	if l.usable || node == 0 || !c.doc.pointed[node] && (!c.doc.listening[node] || holdsUsable(l.kids)) {
		return
	}
	l.usable = true
	if n.Ignored || plain[l.role] || inline[l.role] {
		l.role = clickable
	} else {
		l.states = append(l.states, clickable)
	}
	if l.name == "" {
		l.name = squeeze(contentOf(l.kids))
	}
}

func holdsUsable(lines []*line) bool {
	return slices.ContainsFunc(lines, func(l *line) bool { return l.usable || holdsUsable(l.kids) })
}

// contentOf returns the text of lines.
func contentOf(lines []*line) string {
	var b strings.Builder
	for _, l := range lines {
		if l.role == text {
			b.WriteString(l.name)
			continue
		}
		b.WriteString(" " + l.name + " " + strings.Join(l.cells, " ") + " ")
		if !named[l.role] {
			b.WriteString(contentOf(l.kids))
		}
	}
	return b.String()
}

// join puts texts that follow each other together and cuts long ones into parts.
func join(lines []*line) []*line {
	var joined []*line
	for i := 0; i < len(lines); {
		if lines[i].role != text {
			joined = append(joined, lines[i])
			i++
			continue
		}
		first := *lines[i]
		var b strings.Builder
		b.WriteString(first.name)
		for i++; !first.apart && i < len(lines) && lines[i].role == text && !lines[i].apart; i++ {
			b.WriteString(lines[i].name)
		}
		for part, words := range parts(first.doc.hide(b.String())) {
			l := first
			l.key.part, l.name = part, words
			joined = append(joined, &l)
		}
	}
	return joined
}

// parts cuts a text at spaces.
func parts(whole string) []string {
	var found []string
	whole = strings.TrimSpace(whole)
	for len(whole) > maxPart {
		end := strings.LastIndexFunc(whole[:maxPart], unicode.IsSpace)
		if end <= 0 {
			for end = maxPart; !utf8.RuneStart(whole[end]); end-- {
			}
		}
		found = append(found, whole[:end])
		whole = strings.TrimSpace(whole[end:])
	}
	if whole != "" {
		found = append(found, whole)
	}
	return found
}

// fold returns the line, or only what is below it when the line itself says nothing.
func (l *line) fold() []*line {
	l.dedupe()
	switch {
	case opaque[l.role] && len(l.kids) == 0:
		l.note = "its content can't be read"
	case l.usable:
	case plain[l.role] && l.name == "":
		if len(l.kids) > 1 {
			l.role = ""
			break
		}
		for _, kid := range l.kids {
			kid.apart = true
		}
		return l.kids
	case l.role == "row":
		l.flatten()
	case (cellRoles[l.role] || l.role == "listitem") && l.name == "" && len(l.kids) == 1:
		return l.kids
	}
	return []*line{l}
}

// dedupe removes what the line and the ones below it say twice.
func (l *line) dedupe() {
	if l.usable {
		l.kids = slices.DeleteFunc(l.kids, func(kid *line) bool {
			return kid.role == clickable && len(kid.kids) == 0 && l.says(kid)
		})
	}
	if l.name == "" {
		l.hoist()
		return
	}
	if !named[l.role] && squeeze(l.name) != squeeze(contentOf(l.kids)) {
		return
	}
	l.kids = slices.DeleteFunc(l.kids, func(kid *line) bool { return kid.name != "" && kid.isPlain() && l.says(kid) })
	if !l.usable && len(l.kids) > 0 && strings.Contains(squeeze(contentOf(l.kids)), squeeze(l.name)) {
		l.name = ""
	}
}

// says reports whether the name of the line has the one of another line in it.
func (l *line) says(other *line) bool {
	return strings.Contains(squeeze(l.name), squeeze(other.name))
}

// isPlain reports whether the line has nothing to tell besides its name.
func (l *line) isPlain() bool {
	return !l.usable && len(l.kids) == 0 && len(l.states) == 0 && l.note == ""
}

// hoist gives a line without a name the only text below it.
func (l *line) hoist() {
	if !plain[l.role] && len(l.kids) == 1 && l.kids[0].role == text && len(l.kids[0].name) <= maxText {
		l.name, l.kids = l.kids[0].name, nil
	}
}

// flatten puts a row that has only texts on one line.
func (l *line) flatten() {
	var cells []string
	for _, kid := range l.kids {
		if !cellRoles[kid.role] || kid.usable || len(kid.kids) > 0 || len(kid.states) > 0 {
			return
		}
		cells = append(cells, kid.name)
	}
	if len(cells) > 1 {
		l.name, l.cells, l.kids = "", cells, nil
	}
}

// word returns what the browser says about a property.
func word(value *accessibility.Value) string {
	if value == nil || len(value.Value) == 0 {
		return ""
	}
	var s string
	if unmarshal(value.Value, &s) == nil {
		return s
	}
	return strings.Trim(string(value.Value), `"`)
}

// word is [word] for a text of the page.
func (c *composer) word(value *accessibility.Value) string { return c.doc.hide(word(value)) }

// squeeze returns a text with single spaces.
func squeeze(s string) string { return strings.Join(strings.Fields(s), " ") }

// quoteText shows a text of a page like quote, but keeps the lines of one that has some.
func quoteText(s string, limit int) string {
	if !strings.Contains(strings.TrimSpace(s), "\n") {
		s = squeeze(s)
	}
	short, rest := cut(s, limit)
	if rest > 0 {
		return strconv.Quote(short+"…") + fmt.Sprintf(" (%d more characters)", rest)
	}
	return strconv.Quote(s)
}

// show returns the line as it is printed, without the reference.
func (l *line) show() (before, after string) {
	role := l.role
	if short := shortRole[role]; short != "" {
		role = short
	}
	before = strings.ToLower(role)
	if l.name != "" {
		before += " " + quoteText(l.name, max(maxText, len(l.name)*boolInt(role == text)))
	}
	for i, cell := range l.cells {
		if i > 0 {
			before += " |"
		}
		before += " " + quoteText(cell, maxText)
	}
	for _, state := range l.states {
		after += " " + state
	}
	if l.value != "" {
		after += " value " + quoteText(l.value, maxText)
	}
	after += l.showOptions()
	if l.note != "" {
		after += " (" + l.note + ")"
	}
	return before, after
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (l *line) showOptions() string {
	if len(l.options) == 0 {
		return ""
	}
	shown := " options"
	for i, option := range l.options {
		next := " " + quoteText(option, maxText)
		if len(shown)+len(next) > maxOptions {
			return shown + fmt.Sprintf(" and %d more", len(l.options)-i)
		}
		shown += next
	}
	return shown
}

// visit calls f for the line and everything below it, in the order of the page, until f
// returns false.
func (l *line) visit(f func(*line) bool) bool {
	if !f(l) {
		return false
	}
	for _, kid := range l.kids {
		if !kid.visit(f) {
			return false
		}
	}
	return true
}
