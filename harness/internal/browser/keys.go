package browser

import (
	"fmt"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp/kb"
)

// modifiers are the keys that are held while another one is pressed.
var modifiers = map[string]kb.Modifier{
	"alt": kb.ModifierAlt, "option": kb.ModifierAlt,
	"control": kb.ModifierCtrl, "ctrl": kb.ModifierCtrl,
	"meta": kb.ModifierMeta, "command": kb.ModifierMeta, "cmd": kb.ModifierMeta, "win": kb.ModifierMeta,
	"shift": kb.ModifierShift,
}

// otherNames are common names for keys that the web calls something else.
var otherNames = map[string]string{
	"return": "enter", "esc": "escape", "del": "delete", "ins": "insert", "space": " ", "spacebar": " ",
	"up": "arrowup", "down": "arrowdown", "left": "arrowleft", "right": "arrowright",
	"pgup": "pageup", "pgdn": "pagedown",
}

// namedKeys are the keys by the name that the web has for them, in small letters.
var namedKeys = sync.OnceValue(func() map[string]rune {
	named := map[string]rune{}
	for r, k := range kb.Keys {
		name := strings.ToLower(k.Key)
		if old, taken := named[name]; utf8.RuneCountInString(k.Key) > 1 && (!taken || r < old) {
			named[name] = r
		}
	}
	return named
})

// keystrokes returns the events for a key such as "Enter", "a" or "Control+Shift+K".
func keystrokes(key string) ([]*input.DispatchKeyEventParams, error) {
	name, held := strings.TrimSpace(key), kb.Modifier(0)
	if key == " " {
		name = key
	}
	for {
		first, rest, more := strings.Cut(name, "+")
		modifier, known := modifiers[strings.ToLower(strings.TrimSpace(first))]
		if !more || !known || rest == "" {
			break
		}
		held |= modifier
		name = strings.TrimSpace(rest)
	}
	r, ok := keyNamed(name)
	if !ok {
		return nil, fmt.Errorf("%s is not a key. Give a character, or a name such as Enter, Tab, Escape, ArrowDown or Control+K", quote(key))
	}
	if held&kb.ModifierShift != 0 {
		r = unicode.ToUpper(r)
	}
	var strokes []*input.DispatchKeyEventParams
	for _, stroke := range kb.Encode(r) {
		stroke.Modifiers |= int64(held)
		// With one of these held, a key types nothing.
		if stroke.Type == input.DispatchKeyEventTypeChar && held&^kb.ModifierShift != 0 {
			continue
		}
		strokes = append(strokes, stroke)
	}
	return strokes, nil
}

func keyNamed(name string) (rune, bool) {
	if utf8.RuneCountInString(name) == 1 {
		r, _ := utf8.DecodeRuneInString(name)
		return r, r != utf8.RuneError
	}
	name = strings.ToLower(name)
	if other := otherNames[name]; other != "" {
		name = other
	}
	if name == " " {
		return ' ', true
	}
	r, ok := namedKeys()[name]
	return r, ok
}
