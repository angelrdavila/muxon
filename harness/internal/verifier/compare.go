package verifier

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// failureContext is how many lines around a failure are taken to describe it.
const failureContext = 5

var (
	ansiCode = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)
	duration = regexp.MustCompile(`\(?\b(in )?\d+(\.\d+)?\s?(ns|[µu]s|ms|s|secs?|seconds?|m|min|minutes?)\b\)?`)
	position = regexp.MustCompile(`(:|\bline )\d+(:\d+)?\b`)
	address  = regexp.MustCompile(`\b0x[0-9a-fA-F]+\b`)
	listItem = regexp.MustCompile(`^\d+[).]\s`)

	// timestamp includes the random end of an id that starts with a time.
	timestamp   = regexp.MustCompile(`\b\d{4}[-/]?\d{2}[-/]?\d{2}[T_ -]\d{2}:?\d{2}(:?\d{2})?([.,]\d+)?(Z|[+-]\d{2}:?\d{2}\b)?(-[0-9a-f]{4,}\b)?|\b\d{1,2}:\d{2}:\d{2}([.,]\d+)?\b`)
	uuid        = regexp.MustCompile(`\b[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}\b`)
	longWord    = regexp.MustCompile(`\b[0-9A-Za-z]{7,}\b`)
	hexWord     = regexp.MustCompile(`^([0-9a-f]+|[0-9A-F]+)$`)
	digits      = regexp.MustCompile(`\d+`)
	longDigits  = regexp.MustCompile(`\d{7,}`)
	largeNumber = regexp.MustCompile(`(^|[\s=])\d{4,}\b(\s+[A-Za-z]\w*)?`)

	// passLine matches how test runners usually announce one test that passed.
	passLine = regexp.MustCompile(`^\s*([✓✔√]|(?i:ok|pass(ed)?)\b)|\.{2,}\s*(?i:ok|pass(ed)?)$|\sPASSED(\s+\[\s*\d+%\])?$`)

	countPart   = regexp.MustCompile(`^(\W*(?:\[\w+\]\s*)?)(?:(\d+)(\s+[A-Za-z]+(?: [A-Za-z]+)?)|([A-Za-z]+(?: [A-Za-z]+)?\s*[:=]\s*)(\d+))(\W*)$`)
	failureWord = regexp.MustCompile(`(?i)\b(fail|error)`)
)

// Comparison relates a failed check to the same check before any change.
type Comparison struct {
	// Same means that every failure was there before. It is false when that can't
	// be told from the output.
	Same bool
	// New are lines about failures that the earlier output did not have.
	New []string
}

// Compare looks in after for failures that before did not have. It compares the
// text of the two outputs, so it needs no knowledge of the tool that wrote them.
func Compare(before, after Result) Comparison {
	if !slices.Equal(before.Command, after.Command) ||
		before.Passed || after.Passed || before.TimedOut || after.TimedOut {
		return Comparison{}
	}
	temp := tempPaths(os.TempDir())
	old, now := parseOutput(before.output, temp), parseOutput(after.output, temp)
	if !old.failed() || !now.failed() {
		return Comparison{}
	}

	seen := map[string][]outputLine{}
	for _, l := range old.lines {
		seen[l.text] = append(seen[l.text], l)
	}
	used := map[string]int{}
	var added []string
	fewer := now.passes < old.passes
	for i, l := range now.lines {
		if l.passes || !now.nearFailure(i) {
			continue
		}
		earlier := seen[l.text]
		used[l.text]++
		switch {
		case len(earlier) == 0, l.fails && used[l.text] > len(earlier), moreFailures(l, earlier):
			added = append(added, l.raw)
		case fewerOthers(l, earlier):
			fewer = true
		}
	}
	return Comparison{
		Same: len(added) == 0 && !fewer && after.ExitCode <= before.ExitCode,
		New:  highlights(added),
	}
}

type outputLine struct {
	raw string
	// text is the line without what differs between two runs of the same tests.
	text          string
	fails, passes bool
	// failures and others are the totals that a summary line gives.
	failures, others []int
}

type checkOutput struct {
	lines  []outputLine
	passes int
}

func parseOutput(s string, temp *regexp.Regexp) checkOutput {
	var out checkOutput
	for raw := range strings.Lines(s) {
		raw = strings.TrimSpace(ansiCode.ReplaceAllString(raw, ""))
		if raw == "" {
			continue
		}
		l := newOutputLine(raw, temp)
		if l.passes {
			out.passes++
		}
		out.lines = append(out.lines, l)
	}
	return out
}

func newOutputLine(raw string, temp *regexp.Regexp) outputLine {
	l := outputLine{raw: raw}
	text := raw
	if temp != nil {
		text = temp.ReplaceAllString(text, "#/$1")
	}
	text = timestamp.ReplaceAllString(text, "#")
	text = strings.TrimSpace(duration.ReplaceAllString(text, ""))
	text = listItem.ReplaceAllString(text, "# ")
	text = address.ReplaceAllString(text, "#")
	parts := strings.FieldsFunc(text, func(r rune) bool { return r == ',' || r == ';' || r == '.' })
	for i, part := range parts {
		m := countPart.FindStringSubmatch(part)
		if m == nil {
			continue
		}
		n, err := strconv.Atoi(m[2] + m[5])
		if err != nil {
			continue
		}
		if failureWord.MatchString(m[3] + m[4]) {
			l.failures = append(l.failures, n)
		} else {
			l.others = append(l.others, n)
		}
		parts[i] = m[1] + "#" + m[3] + m[4] + m[6]
	}
	if len(l.failures)+len(l.others) > 0 {
		text = strings.Join(parts, ",")
	}
	text = maskRandom(position.ReplaceAllString(text, "$1#"))
	l.text = strings.Join(strings.Fields(text), " ")
	l.passes = len(l.failures) == 0 && passLine.MatchString(strings.TrimSpace(duration.ReplaceAllString(raw, "")))
	l.fails = !l.passes && looksFailed(raw)
	return l
}

// tempPaths matches paths in dir, the folder for temporary files, also with escaped
// separators. Programs make up new folder names there on every run, so it captures only
// the last part of a path that leads through such a folder. It returns nil when dir is
// relative or the root of the file system.
func tempPaths(dir string) *regexp.Regexp {
	const separator = `[/\\]+`
	parts := strings.FieldsFunc(filepath.Clean(dir), func(r rune) bool { return r == '/' || r == '\\' })
	if !filepath.IsAbs(dir) || filepath.Dir(dir) == filepath.Clean(dir) {
		return nil
	}
	for i, part := range parts {
		parts[i] = regexp.QuoteMeta(part)
	}
	const name = `[^/\\\s"'<>|:;,()]+`
	return regexp.MustCompile(`(?i)` + strings.Join(parts, separator) + separator + name +
		`(?:(?:` + separator + name + `)*` + separator + `(` + name + `))?`)
}

// maskRandom replaces what has the form of a value that a program makes up on every run,
// such as a random id or a process number. A short number stays, and so does a number in
// a name, because it can tell two tests or two results apart.
func maskRandom(text string) string {
	text = uuid.ReplaceAllString(text, "#")
	text = longWord.ReplaceAllStringFunc(text, func(word string) string {
		if looksRandom(word) {
			return "#"
		}
		return word
	})
	text = longDigits.ReplaceAllString(text, "#")
	return largeNumber.ReplaceAllStringFunc(text, func(match string) string {
		if failureWord.MatchString(match) {
			return match
		}
		return digits.ReplaceAllString(match, "#")
	})
}

// looksRandom reports whether word is a hash or a random id, and not a name with a number.
func looksRandom(word string) bool {
	groups := len(digits.FindAllString(word, -1))
	if groups == 0 || digits.FindString(word) == word {
		return false
	}
	return hexWord.MatchString(word) ||
		len(word) >= 16 && (groups > 2 || strings.ToUpper(word) == word)
}

func (o checkOutput) failed() bool {
	return slices.ContainsFunc(o.lines, func(l outputLine) bool { return l.fails })
}

func (o checkOutput) nearFailure(i int) bool {
	near := o.lines[max(0, i-failureContext):min(len(o.lines), i+failureContext+1)]
	return slices.ContainsFunc(near, func(l outputLine) bool { return l.fails })
}

func moreFailures(l outputLine, earlier []outputLine) bool {
	for i, n := range l.failures {
		if !slices.ContainsFunc(earlier, func(e outputLine) bool { return i < len(e.failures) && n <= e.failures[i] }) {
			return true
		}
	}
	return false
}

func fewerOthers(l outputLine, earlier []outputLine) bool {
	for i, n := range l.others {
		if !slices.ContainsFunc(earlier, func(e outputLine) bool { return i < len(e.others) && n >= e.others[i] }) {
			return true
		}
	}
	return false
}
