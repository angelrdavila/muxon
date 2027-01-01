package eval

import (
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/observability"
)

const maxReasonRunes = 110

type toolTally struct {
	calls  int
	failed int
	errors map[string]int
}

func (t *toolTally) add(other *toolTally) {
	t.calls += other.calls
	t.failed += other.failed
	for text, n := range other.errors {
		t.errors[text] += n
	}
}

func newToolTally() *toolTally {
	return &toolTally{errors: map[string]int{}}
}

// traceSummary is what one trace says about how a trial went.
type traceSummary struct {
	tools        map[string]*toolTally
	rounds       int
	verifyFailed int
	lastTool     string
	lastOK       bool
	lastLoop     string
	endReason    string
	endDetail    string
}

func summarizeTrace(events []observability.Event) traceSummary {
	s := traceSummary{tools: map[string]*toolTally{}}
	for _, ev := range events {
		switch ev.Type {
		case "tool.call":
			s.lastTool = ev.Name
			s.tool(ev.Name).calls++
		case "tool.result":
			s.noteResult(ev)
		case "loop.detected":
			s.lastLoop = ev.Reason
		case "verify.run":
			if !ev.Passed {
				s.verifyFailed++
			}
		case "session.end":
			s.rounds = ev.ToolRounds
			s.endReason = ev.Reason
			s.endDetail = ev.Detail
		}
	}
	return s
}

// noteResult pairs a result with its call. Traces from before results had a
// name always wrote a result right after its call.
func (s *traceSummary) noteResult(ev observability.Event) {
	name := ev.Name
	if name == "" {
		name = s.lastTool
	}
	s.lastTool, s.lastOK = name, ev.OK
	if ev.OK {
		return
	}
	tally := s.tool(name)
	tally.failed++
	if text := toolErrorText(ev.Output); text != "" {
		tally.errors[text]++
	}
}

func (s *traceSummary) tool(name string) *toolTally {
	if s.tools[name] == nil {
		s.tools[name] = newToolTally()
	}
	return s.tools[name]
}

// edits counts the changes that went through.
func (s *traceSummary) edits() int {
	n := 0
	for _, name := range []string{"patch", "write", "delete"} {
		if t := s.tools[name]; t != nil {
			n += t.calls - t.failed
		}
	}
	return n
}

// patchBroken reports whether a trial had several patches rejected, and at
// least as many as it had changes go through.
func (s *traceSummary) patchBroken() bool {
	t := s.tools["patch"]
	return t != nil && t.failed >= 3 && t.failed >= s.edits()
}

func toolErrorText(output string) string {
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "<tool_result ") {
			continue
		}
		if line == "</tool_result>" {
			return ""
		}
		return clipReason(line)
	}
	return ""
}

func clipReason(text string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	runes := []rune(strings.TrimSpace(line))
	if len(runes) <= maxReasonRunes {
		return string(runes)
	}
	return string(runes[:maxReasonRunes-1]) + "…"
}
