package tui

import (
	"errors"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/observability"
)

func TestRunningCheckNamesItsCommand(t *testing.T) {
	t.Parallel()
	msg, ok := eventMsg(app.CheckStarted{Command: []string{"zorp", "check"}}).(checkStarted)
	if want := "[harness] verify running: zorp check"; !ok || msg.line() != want {
		t.Errorf("line() = %q, want %q", msg.line(), want)
	}
}

func TestSkippedFilesAreShown(t *testing.T) {
	t.Parallel()
	for want, ev := range map[string]observability.Event{
		"[error] skill left out: zorp/SKILL.md: no description": observability.SkillSkippedEvent(errors.New("zorp/SKILL.md: no description")),
		"[error] design file left out: zorp is not a file":      observability.DesignSkippedEvent(errors.New("zorp is not a file")),
	} {
		if line, ok := FormatEvent(ev); !ok || line != want {
			t.Errorf("FormatEvent() = %q, %t, want %q", line, ok, want)
		}
	}
}

func TestAWaitingCommandIsShown(t *testing.T) {
	t.Parallel()
	waits := app.CommandWaits{Command: []string{"zorp", "check"}}
	if msg := eventMsg(waits); msg != (commandWaits{text: waits.Describe()}) {
		t.Errorf("eventMsg() = %+v", msg)
	}
}
