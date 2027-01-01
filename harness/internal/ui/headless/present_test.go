package headless

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/observability"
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

func TestNDJSONIncludesSkippedFiles(t *testing.T) {
	for kind, event := range map[string]func(error) observability.Event{
		"skill.skipped":  observability.SkillSkippedEvent,
		"design.skipped": observability.DesignSkippedEvent,
	} {
		var buf bytes.Buffer
		p := &Presenter{Mode: ModeJSON, Out: &buf}
		p.Handle(event(errors.New("zorp is broken")))
		if got := buf.String(); !strings.Contains(got, `"type":"`+kind+`"`) || !strings.Contains(got, "zorp is broken") {
			t.Errorf("printed %q", got)
		}
	}
}
