package docx

import (
	"encoding/xml"
	"errors"
	"strconv"
	"strings"
)

const (
	// bodyText is the outline level of what is not a heading.
	bodyText = 9
	// maxBases is how many styles a style can be based on, one on the other.
	maxBases = 32
	// maxStart is the highest number that a list can start with, so that it has no more digits
	// than Markdown allows.
	maxStart = 900_000_000
)

// quoteNames are styles for quotes that need no bar beside the text. Word gives these names
// in every language. A paragraph with a bar is a quote in any style.
var quoteNames = map[string]bool{"quote": true, "intense quote": true, "block text": true, "quotations": true}

// textProperties are the properties of a run or of a style. What is not set is nil.
type textProperties struct {
	style, font                  string
	bold, italic, strike, hidden *bool
}

// over returns the properties with those of a base where they are not set.
func (t textProperties) over(base textProperties) textProperties {
	if t.font == "" {
		t.font = base.font
	}
	t.bold, t.italic = first(t.bold, base.bold), first(t.italic, base.italic)
	t.strike, t.hidden = first(t.strike, base.strike), first(t.hidden, base.hidden)
	return t
}

func first[T any](values ...*T) *T {
	for _, value := range values {
		if value != nil {
			return value
		}
	}
	return nil
}

func isOn(value *bool) bool { return value != nil && *value }

// borders are the lines around a paragraph. A nil one is not set, and "" is no line.
type borders struct{ top, left, bottom, right *string }

func (b borders) over(base borders) borders {
	return borders{first(b.top, base.top), first(b.left, base.left), first(b.bottom, base.bottom), first(b.right, base.right)}
}

func hasLine(border *string) bool { return border != nil && *border != "" }

// quotes returns how many quotes a paragraph with these borders is in. Only a line on the
// left side makes one.
func (b borders) quotes() int {
	if !hasLine(b.left) || hasLine(b.top) || hasLine(b.bottom) || hasLine(b.right) {
		return 0
	}
	return lines(*b.left)
}

// lines returns how many lines a border has, as far as [bar] uses them.
func lines(border string) int {
	switch border {
	case "double":
		return 2
	case "triple":
		return 3
	}
	return 1
}

// paragraphProperties are the properties of a paragraph or of a style. What is not set is
// nil.
type paragraphProperties struct {
	style, align string
	// outline is the level of a heading, from 0.
	outline, indent *int
	list            *string
	level           *int
	borders         borders
	quote           bool
}

func (p paragraphProperties) over(base paragraphProperties) paragraphProperties {
	p.outline, p.indent = first(p.outline, base.outline), first(p.indent, base.indent)
	p.list, p.level = first(p.list, base.list), first(p.level, base.level)
	p.borders = p.borders.over(base.borders)
	p.quote = p.quote || base.quote
	return p
}

// style is a style with what it has from the styles that it is based on.
type style struct {
	base      string
	paragraph paragraphProperties
	text      textProperties
}

// styleSet are the styles of a document.
type styleSet struct {
	byID map[string]style
	// usual is the style of a paragraph that names none, and font the one of a document that
	// has no other.
	usual, font string
}

// usualFont returns the font of a paragraph that names no style.
func (s styleSet) usualFont() string {
	if font := s.byID[s.usual].text.font; font != "" {
		return font
	}
	return s.font
}

func (a *archive) styles(part string) (styleSet, error) {
	set := styleSet{byID: map[string]style{}}
	own := map[string]style{}
	_, err := a.read(part, func(e *elements, start xml.StartElement) error {
		switch start.Name.Local {
		case "docDefaults":
			var defaults style
			err := defaults.read(e)
			set.font = defaults.text.font
			return err
		case "style":
			var s style
			if err := s.read(e); err != nil {
				return err
			}
			id := attribute(start, "styleId")
			own[id] = s
			if usual, ok := lookup(start, "default"); ok && isTrue(usual) && attribute(start, "type") == "paragraph" {
				set.usual = id
			}
		}
		return nil
	})
	if errors.Is(err, errMissing) {
		return set, nil
	}
	for id := range own {
		set.byID[id] = resolve(id, own)
	}
	return set, err
}

// resolve returns a style with the properties of its bases.
func resolve(id string, own map[string]style) style {
	s := own[id]
	base := s.base
	for range maxBases {
		next, ok := own[base]
		if !ok {
			break
		}
		s.paragraph, s.text = s.paragraph.over(next.paragraph), s.text.over(next.text)
		base = next.base
	}
	return s
}

// read reads the properties of a style, or the default ones.
func (s *style) read(e *elements) error {
	name := ""
	err := e.inside(func(start xml.StartElement) (err error) {
		switch start.Name.Local {
		case "name":
			name = strings.ToLower(attribute(start, "val"))
		case "basedOn":
			s.base = attribute(start, "val")
		case "pPr":
			s.paragraph, err = readParagraphProperties(e)
		case "rPr":
			s.text, err = readTextProperties(e)
		case "rPrDefault", "pPrDefault":
			err = s.read(e)
		}
		return err
	})
	if s.paragraph.outline == nil {
		s.paragraph.outline = outlineOf(name)
	}
	s.paragraph.quote = quoteNames[name]
	return err
}

// outlineOf returns the level that a heading or a title of Word has by its name, because not
// every program writes the level. The name is the same in every language.
func outlineOf(name string) *int {
	if name == "title" {
		return new(int)
	}
	if number, ok := strings.CutPrefix(name, "heading "); ok {
		if level, err := strconv.Atoi(number); err == nil && level >= 1 && level <= bodyText {
			level--
			return &level
		}
	}
	return nil
}

func readTextProperties(e *elements) (textProperties, error) {
	var t textProperties
	err := e.inside(func(start xml.StartElement) error {
		on := isTrue(attribute(start, "val"))
		switch start.Name.Local {
		case "rStyle":
			t.style = attribute(start, "val")
		case "rFonts":
			if t.font = attribute(start, "ascii"); t.font == "" {
				t.font = attribute(start, "hAnsi")
			}
		case "b":
			t.bold = &on
		case "i":
			t.italic = &on
		case "strike", "dstrike":
			on = on || isOn(t.strike)
			t.strike = &on
		case "vanish":
			t.hidden = &on
		}
		return nil
	})
	return t, err
}

// isTrue reads a property that is on when it has no value.
func isTrue(value string) bool {
	return value != "0" && value != "false" && value != "off"
}

func readParagraphProperties(e *elements) (paragraphProperties, error) {
	var p paragraphProperties
	err := e.inside(func(start xml.StartElement) error {
		switch start.Name.Local {
		case "pStyle":
			p.style = attribute(start, "val")
		case "outlineLvl":
			p.outline = number(attribute(start, "val"))
		case "jc":
			p.align = attribute(start, "val")
		case "ind":
			p.indent = readIndent(start)
		case "numPr":
			return e.inside(func(start xml.StartElement) error {
				value := attribute(start, "val")
				switch start.Name.Local {
				case "numId":
					p.list = &value
				case "ilvl":
					p.level = number(value)
				}
				return nil
			})
		case "pBdr":
			return e.inside(func(start xml.StartElement) error {
				p.borders.set(start)
				return nil
			})
		}
		return nil
	})
	return p, err
}

func (b *borders) set(start xml.StartElement) {
	line := attribute(start, "val")
	if line == "nil" || line == "none" {
		line = ""
	}
	switch start.Name.Local {
	case "top":
		b.top = &line
	case "left", "start":
		b.left = &line
	case "bottom":
		b.bottom = &line
	case "right", "end":
		b.right = &line
	}
}

func readIndent(start xml.StartElement) *int {
	for _, name := range []string{"left", "start"} {
		if value, ok := lookup(start, name); ok {
			return length(value)
		}
	}
	return nil
}

// units are the units of a length, in twentieths of a point.
var units = map[string]float64{"pt": 20, "pc": 240, "pi": 240, "in": 1440, "cm": 1440 / 2.54, "mm": 144 / 2.54}

// length returns a length in twentieths of a point, which it is in when it has no unit.
func length(value string) *int {
	if split := len(value) - 2; split > 0 {
		if unit, ok := units[value[split:]]; ok {
			size, err := strconv.ParseFloat(value[:split], 64)
			if err != nil {
				return nil
			}
			value = strconv.FormatFloat(size*unit, 'f', 0, 64)
		}
	}
	return number(value)
}

// number returns a number of a document, or nil if it is none.
func number(value string) *int {
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil || parsed != parsed || parsed > maxStart || parsed < -maxStart {
		return nil
	}
	whole := int(parsed)
	return &whole
}

// fixedFonts returns the fonts in which every character has the same width.
func (a *archive) fixedFonts(part string) (map[string]bool, error) {
	fixed := map[string]bool{}
	_, err := a.read(part, func(e *elements, font xml.StartElement) error {
		return e.inside(func(start xml.StartElement) error {
			if start.Name.Local == "pitch" && attribute(start, "val") == "fixed" {
				fixed[attribute(font, "name")] = true
			}
			return nil
		})
	})
	if errors.Is(err, errMissing) {
		err = nil
	}
	return fixed, err
}
