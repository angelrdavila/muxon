package ui

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil/testsession"
)

func TestContextPopover(t *testing.T) {
	testsession.WithSnapshots(t)
	replies := scripted.FixtureFix()
	for i := range replies {
		replies[i].Usage = provider.Usage{InputTokens: 4000, OutputTokens: 100}
	}
	w := open(t, Options{})
	w.show(newSession(t, scripted.New(replies)))
	w.layout()
	w.click("context")
	if !w.widget("context-parts").Open || w.widget("context-summary").Text != app.ContextUnknown {
		t.Errorf("before the first goal the popover shows %q", w.widget("context-summary").Text)
	}
	at, _ := w.ui.Bounds("context")
	w.ui.PointerDown(at.X+at.W/2, at.Y+at.H/2)
	w.ui.PointerUp(at.X+at.W/2, at.Y+at.H/2)
	w.layout()
	if w.widget("context-parts").Open {
		t.Error("a second click does not close the popover")
	}
	w.submit("Fix the failing test")
	w.wait("result", w.shows("Verified"))
	w.click("context")
	if got := w.widget("context-summary").Text; !strings.HasPrefix(got, "4.1k of ") {
		t.Errorf("after the goal the popover shows %q", got)
	}
	text := w.text()
	for _, want := range []string{"Conversation", "Tool calls and results", "Tool descriptions", "Latest reply"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in the popover:\n%s", want, text)
		}
	}
	if !w.widget("context-part-2").Hidden {
		t.Error("pictures are listed, but there are none")
	}
}
