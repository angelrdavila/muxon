package browser

import (
	"fmt"
	"hash/maphash"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/chromedp/cdproto/cdp"
)

const (
	// maxRestLine is what is kept free for the line that says how to see the rest.
	maxRestLine = 200
	// maxAbove is how many lines above the first one are repeated when reading goes on.
	maxAbove = 8
	// maxNear is how much of the text around an element tells it from others.
	maxNear = 80
)

var refForm = regexp.MustCompile(`^e[1-9][0-9]{0,8}$`)

// refs are the names that the caller has for parts of pages. A name is never given twice.
type refs struct {
	last  int
	names map[key]string
	known map[string]shownAs
	seed  maphash.Seed
}

// shownAs is what a reference stood for when it was shown.
type shownAs struct {
	key        key
	role, name string
	// around tells an element from others of the same name. It is zero for the only one.
	around uint64
	// rest is set when the reference names the place where reading goes on, within the
	// part of the page that scope names.
	rest  bool
	scope key
}

func newRefs() *refs {
	return &refs{names: map[key]string{}, known: map[string]shownAs{}, seed: maphash.MakeSeed()}
}

func (r *refs) mint() string {
	r.last++
	return "e" + strconv.Itoa(r.last)
}

// of returns the reference of a line and notes what the line shows now.
func (r *refs) of(p *outline, l *line) string {
	name, ok := r.names[l.key]
	if !ok {
		name = r.mint()
		r.names[l.key] = name
	}
	r.known[name] = shownAs{key: l.key, role: l.role, name: l.name, around: p.around(l)}
	return name
}

// onward returns a reference to go on reading at a line.
func (r *refs) onward(l *line, scope key) string {
	name := r.mint()
	r.known[name] = shownAs{key: l.key, role: l.role, rest: true, scope: scope}
	return name
}

// prune forgets the names for documents that are gone.
func (r *refs) prune(alive map[cdp.LoaderID]bool) {
	maps.DeleteFunc(r.names, func(k key, _ string) bool { return !alive[k.loader] })
	maps.DeleteFunc(r.known, func(_ string, was shownAs) bool { return !alive[was.key.loader] })
}

// outline is a page that was read.
type outline struct {
	root  *line
	refs  *refs
	byKey map[key]*line
	// same counts the elements with the same role and name, and shared are the names that
	// more than one has.
	same   map[[2]string]int
	shared map[string]bool
	// cut is set when something did not fit into what was printed last.
	cut bool
	// texts holds the text of a part of the page that tells its elements from others.
	texts map[*line]string
}

func newOutline(doc *document, r *refs) *outline {
	p := &outline{root: compose(doc), refs: r, byKey: map[key]*line{}, same: map[[2]string]int{}, shared: map[string]bool{}, texts: map[*line]string{}}
	alive := map[cdp.LoaderID]bool{doc.loader: true}
	p.root.visit(func(l *line) bool {
		alive[l.doc.loader] = true
		if l.role != "" {
			if _, taken := p.byKey[l.key]; !taken {
				p.byKey[l.key] = l
			}
			if l.usable {
				if p.same[[2]string{l.role, l.name}]++; p.ambiguous(l) {
					p.shared[l.name] = true
				}
			}
		}
		return true
	})
	r.prune(alive)
	return p
}

// title returns the title of the page.
func (p *outline) title() string {
	for _, n := range p.root.doc.nodes {
		if word(n.Role) == "RootWebArea" {
			return word(n.Name)
		}
	}
	return ""
}

func (p *outline) ambiguous(l *line) bool { return l.usable && p.same[[2]string{l.role, l.name}] > 1 }

// surroundings returns the text of the smallest part of the page around an element that
// has text of its own.
func (p *outline) surroundings(l *line) string {
	for ; l != nil; l = l.parent {
		if _, known := p.texts[l]; !known {
			var words []string
			l.visit(func(l *line) bool {
				if l.role != "" && (l.name != "" && !p.shared[l.name] || len(l.cells) > 0) {
					words = append(words, squeeze(l.name+" "+strings.Join(l.cells, " ")))
				}
				return true
			})
			p.texts[l] = strings.Join(words, " ")
		}
		if p.texts[l] != "" {
			return p.texts[l]
		}
	}
	return ""
}

func (p *outline) around(l *line) uint64 {
	if !p.ambiguous(l) {
		return 0
	}
	return maphash.String(p.refs.seed, p.surroundings(l))
}

// find returns what a reference stands for. It fails when the page does not show that any
// more, so that an old reference never hits something else.
func (p *outline) find(ref string) (*line, shownAs, error) {
	ref = strings.Trim(ref, "[] ")
	was, known := p.refs.known[ref]
	if !known {
		if !refForm.MatchString(ref) {
			return nil, was, fmt.Errorf("%s is not a reference. Give one that the page showed, like e3", quote(ref))
		}
		return nil, was, fmt.Errorf("%s is not on this page. Read the page again and use a reference that it shows", ref)
	}
	now := p.byKey[was.key]
	if was.rest {
		now = p.within(was)
	}
	if now == nil || now.role != was.role {
		return nil, was, fmt.Errorf("%s is no longer on the page. Read the page again and use a reference that it shows", ref)
	}
	if !was.rest && (now.name != was.name || was.around != 0 && p.around(now) != was.around) {
		return nil, was, fmt.Errorf("the page changed at %s since it was shown. Read the page again and use a reference that it shows", ref)
	}
	return now, was, nil
}

// printer prints lines until it is full.
type printer struct {
	*outline
	b     strings.Builder
	limit int
	// scope is the part of the page that is printed.
	scope *line
}

func (p *printer) print(l *line, depth int) bool {
	before, after := l.show()
	indent := strings.Repeat("  ", depth)
	// The longest reference takes 13 bytes with its brackets.
	if p.b.Len()+len(indent)+len(before)+len(after)+14 > p.limit-maxRestLine {
		return false
	}
	p.b.WriteString(indent + before)
	if l.usable {
		p.b.WriteString(" [" + p.refs.of(p.outline, l) + "]")
	}
	p.b.WriteString(after + "\n")
	return true
}

// depth returns how many shown lines are above l, up to the one that is printed first.
func (p *printer) depth(l *line) int {
	depth := 0
	for l != p.scope {
		l = l.parent
		if l == nil {
			break
		}
		if l.role != "" {
			depth++
		}
	}
	return min(depth, 40)
}

// print returns a part of the page: what is below scope, from the line from on, or all of
// it when from is nil. wanted picks the lines, and nil means all of them.
func (p *outline) print(scope, from *line, limit int, wanted map[*line]bool) string {
	out := &printer{outline: p, limit: limit, scope: scope}
	if from != nil {
		out.above(from)
	}
	started, left := from == nil, 0
	var rest *line
	scope.visit(func(l *line) bool {
		started = started || l == from
		switch {
		case !started || l.role == "" || wanted != nil && !wanted[l]:
		case rest != nil:
			left++
		case !out.print(l, out.depth(l)):
			rest = l
			left++
		}
		return true
	})
	p.cut = rest != nil
	if p.cut {
		fmt.Fprintf(&out.b, "%d more lines did not fit. To read on: read with ref %s. To search the whole page: find.\n",
			left, p.refs.onward(rest, scope.key))
	}
	return out.b.String()
}

// above repeats the lines that l is in.
func (p *printer) above(l *line) {
	var chain []*line
	for up := l.parent; up != nil && up != p.scope; up = up.parent {
		if up.role != "" {
			chain = append(chain, up)
		}
	}
	for i := min(len(chain), maxAbove) - 1; i >= 0; i-- {
		p.print(chain[i], p.depth(chain[i]))
	}
}

// within returns the line where reading goes on. It can be a part of a long line.
func (p *outline) within(was shownAs) *line {
	if now := p.byKey[was.key]; now != nil {
		return now
	}
	scope := p.byKey[was.scope]
	if scope == nil || !scope.long() {
		return nil
	}
	for _, kid := range scope.spread().kids {
		if kid.key == was.key {
			return kid
		}
	}
	return nil
}

// read prints the page, the part below a reference, or what follows it when nothing is
// below it.
func (p *outline) read(ref string, limit int) (string, error) {
	if ref == "" {
		return p.print(p.root, nil, limit, nil), nil
	}
	l, was, err := p.find(ref)
	if err != nil {
		return "", err
	}
	switch {
	case was.rest && p.byKey[was.key] == nil:
		return p.print(l.parent, l, limit, nil), nil
	case was.rest && p.byKey[was.scope] != nil:
		return p.print(p.byKey[was.scope], l, limit, nil), nil
	case was.rest:
		return p.print(p.root, l, limit, nil), nil
	case len(l.kids) > 0:
		return p.print(l, nil, limit, nil), nil
	case l.long():
		return p.print(l.spread(), nil, limit, nil), nil
	}
	return p.print(p.root, l, limit, nil), nil
}

// long reports whether show leaves out a part of the line.
func (l *line) long() bool {
	_, name := cut(l.name, maxText)
	_, value := cut(l.value, maxText)
	return l.role != text && name+value > 0 || strings.Contains(l.showOptions(), " more")
}

// spread returns a copy of the line with everything that it holds below it.
func (l *line) spread() *line {
	whole := *l
	whole.kids = nil
	add := func(role, content string) {
		for i, words := range parts(content) {
			kid := &line{key: l.key, doc: l.doc, parent: &whole, role: role, name: words}
			kid.key.part = len(whole.kids) + i + 1
			whole.kids = append(whole.kids, kid)
		}
	}
	add(text, l.name)
	add("value", l.value)
	for _, option := range l.options {
		add("option", option)
	}
	return &whole
}

// search prints the lines that contain a text, each with a reference.
func (p *outline) search(wanted string, limit int) (string, int) {
	wanted = strings.ToLower(squeeze(wanted))
	var b strings.Builder
	found, left := 0, 0
	p.root.visit(func(l *line) bool {
		if l.role == "" || !l.contains(wanted) {
			return true
		}
		found++
		before, after := l.show()
		near := ""
		if p.ambiguous(l) {
			if words, _ := cut(p.surroundings(l), maxNear); words != "" {
				near = " near " + strconv.Quote(words)
			}
		}
		if left > 0 || b.Len()+len(before)+len(after)+len(near)+14 > limit-maxRestLine {
			left++
			return true
		}
		b.WriteString(before + " [" + p.refs.of(p, l) + "]" + after + near + "\n")
		return true
	})
	if left > 0 {
		fmt.Fprintf(&b, "%d more lines contain it. Search for a longer text to see them.\n", left)
	}
	return b.String(), found
}

func (l *line) contains(wanted string) bool {
	for _, content := range slices.Concat([]string{l.name, l.value}, l.cells, l.options) {
		if strings.Contains(strings.ToLower(squeeze(content)), wanted) {
			return true
		}
	}
	return false
}

// changes prints the lines that were not on the page before, for a page that is too long
// to print it all.
func (p *outline) changes(before *outline, limit int) string {
	old := map[string]int{}
	before.root.visit(func(l *line) bool {
		start, end := l.show()
		old[start+end]++
		return true
	})
	wanted := map[*line]bool{}
	p.root.visit(func(l *line) bool {
		start, end := l.show()
		if old[start+end]--; l.role == "" || old[start+end] >= 0 {
			return true
		}
		for up := l; up != nil && !wanted[up]; up = up.parent {
			wanted[up] = true
		}
		return true
	})
	if len(wanted) == 0 {
		return ""
	}
	return p.print(p.root, nil, limit, wanted)
}
