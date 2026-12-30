package tui

import (
	"fmt"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
)

// FormatEvent returns one transcript line for verify and harness events.
// Tool calls render from director.ToolActivity instead.
func FormatEvent(ev observability.Event) (string, bool) {
	switch ev.Type {
	case "verify.run":
		status := "fail"
		if ev.Passed {
			status = "pass"
		}
		return fmt.Sprintf("▸ verify %s", status), true
	case "state.transition":
		if ev.To == "verifying" {
			return "[harness] verify running", true
		}
		return "", false
	case "escalate":
		return fmt.Sprintf("[harness] escalating to %s (%s)", ev.ToModel, ev.Reason), true
	case "escalate.skipped":
		return "[harness] not escalated: " + ev.Reason, true
	case "vision.off":
		return "[harness] " + app.PicturesUnseen, true
	case "vision.refused":
		return "[harness] " + app.PicturesRefused, true
	case "test.record":
		if ev.OK {
			return "▸ test record saved", true
		}
		return "[error] test record not saved: " + ev.Error, true
	case "skill.skipped":
		return "[error] skill left out: " + ev.Error, true
	case "design.skipped":
		return "[error] design file left out: " + ev.Error, true
	case "loop.detected":
		return "[harness] loop detected", true
	default:
		return "", false
	}
}
