package tui

import (
	"errors"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
)

func TestSkippedSkillIsShown(t *testing.T) {
	line, ok := FormatEvent(observability.SkillSkippedEvent(errors.New("zorp/SKILL.md: no description")))
	if want := "[error] skill left out: zorp/SKILL.md: no description"; !ok || line != want {
		t.Errorf("FormatEvent() = %q, %t, want %q", line, ok, want)
	}
}
