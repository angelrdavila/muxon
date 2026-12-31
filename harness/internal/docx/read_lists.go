package docx

import (
	"encoding/xml"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// noList is the number of a list that takes a paragraph out of the list of its style.
const noList = "0"

// listLevel is one level of a list. A nil start or an empty format is not set.
type listLevel struct {
	start         *int
	format, label string
	style         string
	indent        *int
}

func (l listLevel) isBullet() bool { return l.format == "bullet" }

// definition is what lists that look the same have in common. They also count together.
type definition struct {
	levels [lastLevel + 1]listLevel
	// style is the style of a list that has the levels instead.
	style string

	counts  [lastLevel + 1]int
	started [lastLevel + 1]bool
}

// listUse is a list of the document.
type listUse struct {
	definition string
	starts     map[int]int
	levels     map[int]listLevel
	used       bool
}

type listSet struct {
	definitions map[string]*definition
	uses        map[string]*listUse
}

func (a *archive) lists(part string) (listSet, error) {
	set := listSet{definitions: map[string]*definition{}, uses: map[string]*listUse{}}
	_, err := a.read(part, func(e *elements, start xml.StartElement) error {
		switch start.Name.Local {
		case "abstractNum":
			d := &definition{}
			set.definitions[attribute(start, "abstractNumId")] = d
			return d.read(e)
		case "num":
			use := &listUse{starts: map[int]int{}, levels: map[int]listLevel{}}
			set.uses[attribute(start, "numId")] = use
			return use.read(e)
		}
		return nil
	})
	if errors.Is(err, errMissing) {
		err = nil
	}
	return set, err
}

func (d *definition) read(e *elements) error {
	return e.inside(func(start xml.StartElement) error {
		switch start.Name.Local {
		case "numStyleLink":
			d.style = attribute(start, "val")
		case "lvl":
			level, err := readLevel(e)
			d.levels[levelOf(number(attribute(start, "ilvl")))] = level
			return err
		}
		return nil
	})
}

func (u *listUse) read(e *elements) error {
	return e.inside(func(start xml.StartElement) error {
		switch start.Name.Local {
		case "abstractNumId":
			u.definition = attribute(start, "val")
		case "lvlOverride":
			at := levelOf(number(attribute(start, "ilvl")))
			return e.inside(func(start xml.StartElement) error {
				switch start.Name.Local {
				case "startOverride":
					if value := number(attribute(start, "val")); value != nil {
						u.starts[at] = *value
					}
				case "lvl":
					level, err := readLevel(e)
					u.levels[at] = level
					return err
				}
				return nil
			})
		}
		return nil
	})
}

// levelOf returns a level that a list can have.
func levelOf(value *int) int {
	if value == nil {
		return 0
	}
	return min(max(*value, 0), lastLevel)
}

func readLevel(e *elements) (listLevel, error) {
	var level listLevel
	err := e.inside(func(start xml.StartElement) error {
		switch start.Name.Local {
		case "start":
			level.start = number(attribute(start, "val"))
		case "numFmt":
			level.format = attribute(start, "val")
		case "lvlText":
			level.label = attribute(start, "val")
		case "pStyle":
			level.style = attribute(start, "val")
		case "pPr":
			properties, err := readParagraphProperties(e)
			level.indent = properties.indent
			return err
		}
		return nil
	})
	return level, err
}

// listed is the place of a paragraph in a list.
type listed struct {
	listLevel
	level, number int
	// text is the label as the document shows it.
	text string
	from *definition
}

// isUnseen reports whether the paragraph has a level but nothing that shows it.
func (l listed) isUnseen() bool { return l.format == noMark && strings.TrimSpace(l.text) == "" }

// count returns the place of the next paragraph of a list, or nil if there is no such list.
// It counts as Word does, so it has to be called for each paragraph in turn.
func (s listSet) count(p paragraphProperties, styles styleSet) *listed {
	if p.list == nil || *p.list == noList {
		return nil
	}
	use, d := s.find(*p.list, styles)
	if d == nil {
		return nil
	}
	at := levelOf(p.level)
	if p.level == nil {
		at = d.levelOf(p.style)
	}
	d.next(use, at)
	level := use.level(d, at)
	return &listed{listLevel: level, level: at, number: d.counts[at], text: d.labelOf(use, level.label), from: d}
}

// next counts one paragraph at a level.
func (d *definition) next(use *listUse, at int) {
	if !use.used {
		use.used = true
		for i := range use.starts {
			d.started[i] = false
		}
	}
	for i := range at {
		if !d.started[i] {
			d.counts[i] = use.start(d, i)
		}
	}
	if d.started[at] {
		d.counts[at]++
	} else {
		d.started[at], d.counts[at] = true, use.start(d, at)
	}
	for i := at + 1; i <= lastLevel; i++ {
		d.started[i] = false
	}
}

// find returns a list and its definition, which a style may have for it.
func (s listSet) find(list string, styles styleSet) (*listUse, *definition) {
	use := s.uses[list]
	if use == nil {
		return nil, nil
	}
	d := s.definitions[use.definition]
	if d == nil || d.style == "" {
		return use, d
	}
	if styled := styles.byID[d.style].paragraph.list; styled != nil && s.uses[*styled] != nil {
		if real := s.definitions[s.uses[*styled].definition]; real != nil {
			return use, real
		}
	}
	return use, d
}

// levelOf returns the level that belongs to a style.
func (d *definition) levelOf(style string) int {
	for i, level := range d.levels {
		if style != "" && level.style == style {
			return i
		}
	}
	return 0
}

func (u *listUse) level(d *definition, at int) listLevel {
	if own, ok := u.levels[at]; ok {
		return own
	}
	return d.levels[at]
}

func (u *listUse) start(d *definition, at int) int {
	if start, ok := u.starts[at]; ok {
		return max(start, 0)
	}
	if start := u.level(d, at).start; start != nil {
		return max(*start, 0)
	}
	return 1
}

var levelNumber = regexp.MustCompile(`%[1-9]`)

// labelOf returns the text of a label like "%1.%2", with a number for each level.
func (d *definition) labelOf(use *listUse, label string) string {
	return levelNumber.ReplaceAllStringFunc(label, func(name string) string {
		at := int(name[1] - '1')
		return format(d.counts[at], use.level(d, at).format)
	})
}

// format returns a number in a format of Word. A format that is not known has digits.
func format(number int, format string) string {
	switch format {
	case "lowerLetter":
		return strings.ToLower(letters(number))
	case "upperLetter":
		return letters(number)
	case "lowerRoman":
		return strings.ToLower(roman(number))
	case "upperRoman":
		return roman(number)
	case "none":
		return ""
	}
	return strconv.Itoa(number)
}

// letters counts A to Z, AA to ZZ and so on, as Word does.
func letters(number int) string {
	if number < 1 || number > 26*10 {
		return strconv.Itoa(number)
	}
	return strings.Repeat(string(rune('A'+(number-1)%26)), (number-1)/26+1)
}

func roman(number int) string {
	if number < 1 || number > 3999 {
		return strconv.Itoa(number)
	}
	var out strings.Builder
	for _, digit := range []struct {
		value int
		text  string
	}{{1000, "M"}, {900, "CM"}, {500, "D"}, {400, "CD"}, {100, "C"}, {90, "XC"}, {50, "L"}, {40, "XL"}, {10, "X"}, {9, "IX"}, {5, "V"}, {4, "IV"}, {1, "I"}} {
		for number >= digit.value {
			out.WriteString(digit.text)
			number -= digit.value
		}
	}
	return out.String()
}
