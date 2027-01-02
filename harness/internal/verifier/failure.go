package verifier

import (
	"fmt"
	"regexp"
	"strings"
)

const (
	maxHighlights     = 10
	maxHighlightBytes = 300
)

// failureLine matches how test runners, compilers and linters usually announce a
// problem. It names no tool, and the output it is applied to is always shown too.
var failureLine = regexp.MustCompile(`(?i)\b(fail(ed|ure|ures|ing)?|errors?|panic(ked)?|exception|traceback|assert\w*|undefined|cannot|expected)\b|\w(Error|Exception)\b|[✕✗✘×]`)

// noFailures matches summaries such as "0 failed" or "no errors".
var noFailures = regexp.MustCompile(`(?i)\b(0|no|without) (fail|error|exception)\w*`)

func looksFailed(line string) bool {
	return failureLine.MatchString(noFailures.ReplaceAllString(line, ""))
}

// highlights returns the first distinct lines that look like failures.
func highlights(lines []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" || seen[line] || !looksFailed(line) {
			continue
		}
		seen[line] = true
		if len(line) > maxHighlightBytes {
			line = strings.ToValidUTF8(line[:maxHighlightBytes], "") + "…"
		}
		out = append(out, line)
		if len(out) == maxHighlights {
			break
		}
	}
	return out
}

// FormatVerifyFailure builds the model-facing verify failure text. It always
// carries the end of the output, because the model can't fix an error it isn't
// shown, and lines from the part that was cut that look like failures.
func FormatVerifyFailure(res Result) string {
	var b strings.Builder
	b.WriteString("verify failed: " + strings.Join(res.Command, " ") + "\n")
	if res.TimedOut {
		fmt.Fprintf(&b, "It did not finish within %s and was stopped. Either something hangs, such as an endless loop or a program that waits for input, or the check needs more time than that.\n", res.Timeout)
	}
	if len(res.Highlights) > 0 {
		b.WriteString("from the earlier output, which was cut:\n" + strings.Join(res.Highlights, "\n") + "\n")
	}
	if res.Excerpt != "" {
		b.WriteString("output:\n" + res.Excerpt)
	}
	return b.String()
}
