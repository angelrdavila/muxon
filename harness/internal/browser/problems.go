package browser

import (
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/chromedp/cdproto/log"
	"github.com/chromedp/cdproto/runtime"

	"github.com/angelrdavila/muxon/harness/internal/mask"
)

const (
	// maxNoted is how many different lines a journal keeps between two calls.
	maxNoted = 40
	// maxText is how many characters of a name, a value or a message are shown.
	maxText = 300
)

// journal keeps what happened since the last call. A page can cause any number of lines,
// so only the first different ones are kept, and the others are counted.
type journal struct {
	lines []string
	count map[string]int
	more  int
}

func (j *journal) add(line string) {
	if j.count[line] == 0 && len(j.lines) == maxNoted {
		j.more++
		return
	}
	if j.count == nil {
		j.count = map[string]int{}
	}
	if j.count[line] == 0 {
		j.lines = append(j.lines, line)
	}
	j.count[line]++
}

// drop forgets a line.
func (j *journal) drop(line string) {
	j.lines = slices.DeleteFunc(j.lines, func(l string) bool { return l == line })
	delete(j.count, line)
}

// take returns the lines and empties the journal.
func (j *journal) take() []string {
	var lines []string
	for _, line := range j.lines {
		if n := j.count[line]; n > 1 {
			line += fmt.Sprintf(" (%d times)", n)
		}
		lines = append(lines, line)
	}
	if j.more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", j.more))
	}
	*j = journal{}
	return lines
}

func (e *engine) note(line string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.notices.add(line)
}

func (e *engine) logged(_ *session, event runtime.EventConsoleAPICalled) {
	if event.Type != runtime.ConsoleAPICalledTypeError && event.Type != runtime.ConsoleAPICalledTypeAssert {
		return
	}
	words := make([]string, 0, len(event.Args))
	for _, arg := range event.Args {
		words = append(words, shown(arg))
	}
	text := strings.Join(words, " ")
	if event.Type == runtime.ConsoleAPICalledTypeAssert {
		text = "Assertion failed: " + text
	}
	e.complain(text, topOf(event.StackTrace))
}

func (e *engine) thrown(_ *session, event runtime.EventExceptionThrown) {
	details := event.ExceptionDetails
	text := details.Text
	if details.Exception != nil {
		text += " " + shown(details.Exception)
	}
	where := topOf(details.StackTrace)
	if where == "" && details.URL != "" {
		where = position(details.URL, details.LineNumber)
	}
	e.complain(text, where)
}

// reported takes in what the browser itself writes to the console.
func (e *engine) reported(_ *session, event log.EventEntryAdded) {
	entry := event.Entry
	// Failed requests and the errors of workers are reported on their own as well.
	if entry.Level != log.EntryLevelError || entry.Source == log.EntrySourceWorker || entry.NetworkRequestID != "" {
		return
	}
	where := ""
	if entry.URL != "" {
		where = position(entry.URL, entry.LineNumber)
	}
	e.complain(entry.Text, where)
}

func (e *engine) complain(text, where string) {
	line := "console: " + quote(text)
	if where != "" {
		line += " (" + where + ")"
	}
	e.problems.add(line)
}

// shown returns the first line of what the console shows for a value.
func shown(value *runtime.RemoteObject) string {
	text := value.Description
	var plain string
	switch {
	case value.Type == runtime.RemoteObjectTypeString && unmarshal(value.Value, &plain) == nil:
		text = plain
	case value.Type == runtime.RemoteObjectTypeUndefined:
		text = "undefined"
	case value.UnserializableValue != "":
		text = string(value.UnserializableValue)
	case text == "":
		text = string(value.Value)
	}
	if value.Subtype == runtime.RemoteObjectSubtypeError {
		text, _, _ = strings.Cut(text, "\n")
	}
	return text
}

// topOf returns the place in a script where something happened.
func topOf(stack *runtime.StackTrace) string {
	if stack == nil || len(stack.CallFrames) == 0 {
		return ""
	}
	return position(stack.CallFrames[0].URL, stack.CallFrames[0].LineNumber)
}

// position names a line of a script. The browser counts lines from zero.
func position(script string, line int64) string {
	if u, err := url.Parse(script); err == nil && u.Path != "" {
		if name := u.EscapedPath()[strings.LastIndex(u.EscapedPath(), "/")+1:]; name != "" {
			script = name
		}
	}
	if script == "" {
		return ""
	}
	return quoteURL(script) + ":" + strconv.FormatInt(line+1, 10)
}

// quote shows text of a page. What is quoted can't look like something that muxon says.
func quote(text string) string {
	text = strings.Join(strings.Fields(mask.Text(text)), " ")
	short, rest := cut(text, maxText)
	if rest > 0 {
		return strconv.Quote(short+"…") + fmt.Sprintf(" (%d more characters)", rest)
	}
	return strconv.Quote(text)
}

// cut returns the first limit characters of text and how many follow.
func cut(text string, limit int) (string, int) {
	if len(text) <= limit {
		return text, 0
	}
	n := 0
	for i := range text {
		if n == limit {
			return text[:i], utf8.RuneCountInString(text[i:])
		}
		n++
	}
	return text, 0
}

// quoteURL shows an address or the name of a file. It returns one word without quotes and
// brackets, so that it can't look like something that muxon says.
func quoteURL(address string) string {
	short, rest := cut(mask.Text(address), maxText)
	var b strings.Builder
	for _, r := range short {
		if r == ' ' || !unicode.IsPrint(r) || strings.ContainsRune(`"'[]()<>`, r) {
			b.WriteString(url.QueryEscape(string(r)))
		} else {
			b.WriteRune(r)
		}
	}
	if rest > 0 {
		b.WriteString("…")
	}
	return strings.ReplaceAll(b.String(), "+", "%20")
}

// plainWord shows a word that a page or a server may have chosen.
func plainWord(word string) string {
	word, _ = cut(mask.Text(word), 100)
	return strings.Map(func(r rune) rune {
		if r == ' ' || r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || strings.ContainsRune("_-.:,", r) {
			return r
		}
		return -1
	}, word)
}
