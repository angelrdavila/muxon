package tui

import (
	"errors"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
)

func TestSkippedFilesAreShown(t *testing.T) {
	for want, ev := range map[string]observability.Event{
		"[error] skill left out: zorp/SKILL.md: no description": observability.SkillSkippedEvent(errors.New("zorp/SKILL.md: no description")),
		"[error] design file left out: zorp is not a file":      observability.DesignSkippedEvent(errors.New("zorp is not a file")),
	} {
		if line, ok := FormatEvent(ev); !ok || line != want {
			t.Errorf("FormatEvent() = %q, %t, want %q", line, ok, want)
		}
	}
}
