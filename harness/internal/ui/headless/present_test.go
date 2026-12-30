package headless

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
)

func TestNDJSONIncludesSessionEnd(t *testing.T) {
	var buf bytes.Buffer
	p := &Presenter{Mode: ModeJSON, Out: &buf}
	p.Handle(observability.StateTransitionEvent("acting", "tooling", ""))
	p.Handle(observability.SessionEndEvent("done", "verified", observability.UsageTotals{}, 1, 1, 0, 0, 0))
	if !strings.Contains(buf.String(), `"type":"session.end"`) {
		t.Fatalf("%s", buf.String())
	}
}

func TestNDJSONIncludesSkippedSkills(t *testing.T) {
	var buf bytes.Buffer
	p := &Presenter{Mode: ModeJSON, Out: &buf}
	p.Handle(observability.SkillSkippedEvent(errors.New("zorp/SKILL.md: no description")))
	if got := buf.String(); !strings.Contains(got, `"type":"skill.skipped"`) || !strings.Contains(got, "zorp/SKILL.md: no description") {
		t.Errorf("printed %q", got)
	}
}
