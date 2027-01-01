package ui

import (
	"math"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func TestMuxonTitleInTheMiddleOfANewChat(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, scripted.New(scripted.FixtureFix())))
	w.layout()
	if !w.ui.Visible("chat-empty") || w.ui.Visible("messages") {
		t.Fatalf("a new session does not show the muxon title:\n%s", w.text())
	}
	area, _ := w.ui.Bounds("chat-empty")
	holder, _ := w.ui.Bounds("messages-holder")
	title, _ := w.ui.Bounds("chat-empty-title")
	if math.Abs((area.X+area.W/2)-(holder.X+holder.W/2)) > 2 || math.Abs((area.Y+area.H/2)-(holder.Y+holder.H/2)) > 2 {
		t.Errorf("the title is at %+v, not in the middle of %+v", area, holder)
	}
	if math.Abs((title.X+title.W/2)-(holder.X+holder.W/2)) > 2 {
		t.Errorf("the title %+v is not centered in %+v", title, holder)
	}
	w.submit("Fix the failing test")
	w.wait("result", w.shows("Verified"))
	if w.ui.Visible("chat-empty") || !w.ui.Visible("messages") {
		t.Errorf("the muxon title stays after the first goal:\n%s", w.text())
	}
	if problems := w.problems(); len(problems) > 0 {
		t.Errorf("errors: %v", problems)
	}
}

func TestNoMuxonTitleInAChatThatHasMessages(t *testing.T) {
	w := open(t, Options{})
	session := newSession(t, scripted.New(scripted.FixtureFix()))
	w.show(session)
	w.layout()
	w.feed(app.GoalStarted{Text: "an earlier goal"}, app.AssistantText{Text: "Done."})
	if w.ui.Visible("chat-empty") || !w.ui.Visible("messages") {
		t.Errorf("the muxon title shows over a conversation:\n%s", w.text())
	}
}
