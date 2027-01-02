// Package mask replaces the values of the user's secrets in text, before a model, a file or a
// screen gets it. It is a safety net: it knows the values and their common encodings, and a
// program can write a value in a form that is not among them.
package mask

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
)

// Shortest is the fewest bytes of a value that can be masked. Shorter ones would also be found
// in other text, and the gaps would tell what they are.
const Shortest = 8

// pattern is one form of a value.
type pattern struct{ form, name string }

// table has the patterns by their first byte, the longest first. It never changes.
type table [256][]pattern

var (
	adding sync.Mutex
	known  = map[pattern]bool{}
	tables atomic.Pointer[table]
)

// Add masks a value from now on, until the program ends. It is shown as the name.
func Add(name, value string) {
	adding.Lock()
	defer adding.Unlock()
	if len(value) < Shortest || known[pattern{value, name}] {
		return
	}
	known[pattern{value, name}] = true
	next := &table{}
	if now := tables.Load(); now != nil {
		*next = *now
	}
	for _, form := range forms(value) {
		first := form[0]
		next[first] = append(slices.Clip(next[first]), pattern{form, name})
		slices.SortStableFunc(next[first], func(a, b pattern) int { return cmp.Compare(len(b.form), len(a.form)) })
	}
	tables.Store(next)
}

// Forget masks nothing any longer. It is only for tests, whose values would change what the next
// ones get.
func Forget() {
	adding.Lock()
	defer adding.Unlock()
	clear(known)
	tables.Store(nil)
}

// Any reports whether there is a value to mask.
func Any() bool { return tables.Load() != nil }

// Label is what stands for the value of a secret. It needs no escapes in JSON.
func Label(name string) string { return "[secret:" + name + "]" }

// Text returns text with [Label] in the place of each value. A value that is cut off at the end
// counts from half its length.
func Text(text string) string {
	now := tables.Load()
	if now == nil {
		return text
	}
	masked, _ := now.scan(text, true)
	return masked
}

// Texts is [Text] for each of texts, which it does not change.
func Texts(texts []string) []string {
	if tables.Load() == nil {
		return texts
	}
	masked := slices.Clone(texts)
	for i := range masked {
		masked[i] = Text(masked[i])
	}
	return masked
}

// JSON is [Text] for valid JSON, which stays valid, also if a number has the digits of a value.
func JSON(raw json.RawMessage) json.RawMessage {
	if tables.Load() == nil {
		return raw
	}
	masked := json.RawMessage(Text(string(raw)))
	if json.Valid(masked) || !json.Valid(raw) {
		return masked
	}
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return json.RawMessage(`null`)
	}
	masked, err := json.Marshal(maskValue(value))
	if err != nil {
		return json.RawMessage(`null`)
	}
	return masked
}

func maskValue(value any) any {
	switch value := value.(type) {
	case string:
		return Text(value)
	case json.Number:
		if masked := Text(value.String()); masked != value.String() {
			return masked
		}
	case []any:
		for i := range value {
			value[i] = maskValue(value[i])
		}
	case map[string]any:
		masked := make(map[string]any, len(value))
		for key, v := range value {
			masked[Text(key)] = maskValue(v)
		}
		return masked
	}
	return value
}

// scan masks text. Unless final is set, it stops where more text could complete a value, and
// returns the text from there on.
func (t *table) scan(text string, final bool) (masked, held string) {
	var out strings.Builder
	done := 0
	for at := 0; at < len(text); {
		length, name, wait := t.match(text[at:], final)
		if wait {
			out.WriteString(text[done:at])
			return out.String(), text[at:]
		}
		if length == 0 {
			at++
			continue
		}
		out.WriteString(text[done:at])
		out.WriteString(Label(name))
		at += length
		done = at
	}
	if done == 0 {
		return text, ""
	}
	out.WriteString(text[done:])
	return out.String(), ""
}

// match returns how much of the start of text is a value. wait says that it takes more text to
// know.
func (t *table) match(text string, final bool) (length int, name string, wait bool) {
	for _, p := range t[text[0]] {
		switch {
		case strings.HasPrefix(text, p.form):
			return len(p.form), p.name, false
		case len(text) >= len(p.form) || !strings.HasPrefix(p.form, text):
		case !final:
			return 0, "", true
		case len(text) >= max(Shortest, (len(p.form)+1)/2):
			return len(text), p.name, false
		}
	}
	return 0, "", false
}
