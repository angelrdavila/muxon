package ui

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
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

func TestContextAfterComingBack(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("One")
	w.lists("0: *" + state.Untitled + " One")
	first := w.use(scripted.New([]provider.Response{{Text: "Hello.", Usage: provider.Usage{InputTokens: 4000, OutputTokens: 100}}}))
	w.submit("Hey")
	w.wait("end of the goal", func() bool { return !first.Running() && !w.chat.prompt.Busy() })
	want := w.chat.chat.Status().Usage
	w.click(sessionRowID(0, "One"))
	w.wait("other session", func() bool { return w.chat.session.ID() == "One" })
	if got := w.widget("context-summary").Text; got != app.ContextUnknown {
		t.Errorf("the other session shows the context %q", got)
	}
	w.wait("end of the first session", func() bool { return first.Send("x") == app.ErrClosed })
	w.click(sessionRowID(0, first.ID()))
	w.wait("first session", func() bool { return w.chat.session.ID() == first.ID() })
	w.layout()
	if got := w.widget("context-summary").Text; got != want.ContextSummary() || !strings.HasPrefix(got, "4.1k of ") || w.chat.context.share == 0 {
		t.Errorf("after coming back the popover shows %q, want %q", got, want.ContextSummary())
	}
}
