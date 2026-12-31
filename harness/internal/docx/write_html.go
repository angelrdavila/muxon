package docx

import (
	"html"
	"regexp"
	"strings"

	"github.com/yuin/goldmark/ast"
)

var (
	htmlTag     = regexp.MustCompile(`(?s)<(/?)([A-Za-z][A-Za-z0-9-]*)((?:[^>"']|"[^"]*"|'[^']*')*)>`)
	htmlUnseen  = regexp.MustCompile(`(?is)<!--.*?-->|<\?.*?\?>|<![a-z].*?>|<script\b.*?</script\s*>|<style\b.*?</style\s*>`)
	htmlSpace   = regexp.MustCompile(`\s+`)
	htmlSource  = regexp.MustCompile(`(?is)(?:^|\s)src\s*=\s*("[^"]*"|'[^']*'|[^\s"'>]+)`)
	htmlAltText = regexp.MustCompile(`(?is)(?:^|\s)alt\s*=\s*("[^"]*"|'[^']*'|[^\s"'>]+)`)
)

// voidTags never have an end, and inlineTags don't start a line of their own.
var (
	voidTags   = names("area base br col embed hr img input link meta source track wbr")
	inlineTags = names("a abbr b bdi bdo cite code data del dfn em font i img ins kbd label mark q s samp small span strong sub sup time tt u var wbr")
)

func names(list string) map[string]bool {
	set := map[string]bool{}
	for _, name := range strings.Fields(list) {
		set[name] = true
	}
	return set
}

// pairedTags returns the names of the elements that the HTML in a text both opens and
// closes. Any other tag is most likely no HTML, but something like <path>, and stays.
func pairedTags(root ast.Node, source []byte) map[string]bool {
	opened, paired := map[string]bool{}, map[string]bool{}
	closed := map[string]bool{}
	_ = ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) { // the function has no errors
		if !entering {
			return ast.WalkContinue, nil
		}
		var raw string
		switch n := n.(type) {
		case *ast.RawHTML:
			raw = string(n.Segments.Value(source))
		case *ast.HTMLBlock:
			raw = blockSource(n, source)
		}
		for _, tag := range htmlTag.FindAllStringSubmatch(raw, -1) {
			if name := strings.ToLower(tag[2]); tag[1] == "" {
				opened[name] = true
			} else {
				closed[name] = true
			}
		}
		return ast.WalkContinue, nil
	})
	for name := range opened {
		paired[name] = closed[name]
	}
	return paired
}

func blockSource(n *ast.HTMLBlock, source []byte) string {
	raw := string(n.Lines().Value(source))
	if n.HasClosure() {
		raw += string(n.ClosureLine.Value(source))
	}
	return raw
}

// tag writes what a reader sees of one HTML tag in a text.
func (d *writer) tag(raw string, look look) {
	parts := htmlTag.FindStringSubmatch(raw)
	if parts == nil {
		return
	}
	switch name := strings.ToLower(parts[2]); {
	case name == "br":
		d.write("\n", look)
	case name == "img":
		d.picture(pictureName(value(htmlSource, parts[3])), value(htmlAltText, parts[3]), look)
	case !voidTags[name] && !d.tags[name]:
		d.write(raw, look)
	}
}

// value returns the value of an attribute.
func value(attribute *regexp.Regexp, attributes string) string {
	found := attribute.FindStringSubmatch(attributes)
	if found == nil {
		return ""
	}
	return html.UnescapeString(strings.Trim(found[1], `"'`))
}

// htmlBlock writes the text and the pictures of a block of HTML, a paragraph for each line
// that a browser would show.
func (d *writer) htmlBlock(n *ast.HTMLBlock, at place) {
	source := htmlUnseen.ReplaceAllString(blockSource(n, d.source), "")
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(source)), "<pre") {
		d.code(strings.Trim(html.UnescapeString(htmlTag.ReplaceAllString(source, "")), "\n"), at)
		return
	}
	var line []string
	end := func() {
		if strings.TrimSpace(strings.Join(line, "")) != "" {
			d.paragraph(at.style, at, func() { d.htmlLine(line) })
		}
		line = nil
	}
	position := 0
	for _, found := range htmlTag.FindAllStringSubmatchIndex(source, -1) {
		line = append(line, source[position:found[0]])
		position = found[1]
		name := strings.ToLower(source[found[4]:found[5]])
		switch {
		case name == "img" || !voidTags[name] && !d.tags[name]:
			line = append(line, source[found[0]:found[1]])
		case !inlineTags[name]:
			end()
		}
	}
	line = append(line, source[position:])
	end()
}

// htmlLine writes pieces of HTML, each of which is a tag or text.
func (d *writer) htmlLine(pieces []string) {
	started := false
	for _, piece := range pieces {
		if htmlTag.MatchString(piece) {
			d.tag(piece, look{})
			started = true
			continue
		}
		piece = htmlSpace.ReplaceAllString(html.UnescapeString(piece), " ")
		if !started {
			piece = strings.TrimLeft(piece, " ")
		}
		d.write(piece, look{})
		started = started || piece != ""
	}
}
