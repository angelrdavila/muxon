package ui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// makes is a reply that makes a file.
func makes(t *testing.T, name, content string) provider.Response {
	t.Helper()
	args, err := json.Marshal(map[string]string{"path": name, "content": content})
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: name, Name: "write", Arguments: args}}}
}

// passingSession returns a session in a project whose tests pass.
func passingSession(t *testing.T, p provider.Provider) *app.Session {
	t.Helper()
	session := newSession(t, p)
	file := filepath.Join(session.Workspace(), "sum.go")
	source, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	write(t, session.Workspace(), "sum.go", strings.Replace(string(source), "a - b", "a + b", 1))
	return session
}

// endlessAfter thinks forever once its model has given left replies.
type endlessAfter struct {
	provider.Provider
	left *atomic.Int32
}

func (p endlessAfter) Complete(ctx context.Context, request provider.Request) (provider.Response, error) {
	if p.left.Add(-1) < 0 {
		return endless{}.Complete(ctx, request)
	}
	return p.Provider.Complete(ctx, request)
}

// nameOf is what a screen reader calls a widget.
func (w *testWindow) nameOf(id string) string {
	for _, node := range w.ui.AccessibilityTree() {
		if node.WidgetID == id {
			return node.Name
		}
	}
	return ""
}

// undoRow is the ID of the message that has the undo button, or empty.
func (w *testWindow) undoRow() string {
	at, ok := w.ui.Lookup(undoID)
	if !ok {
		return ""
	}
	return strings.TrimSuffix(at.Parent, "-actions")
}

// replies are the IDs of the replies in the chat.
func (w *testWindow) replies() []string {
	var ids []string
	for _, row := range w.chat.chat.Rows() {
		if row.Kind == state.Reply {
			ids = append(ids, row.ID)
		}
	}
	return ids
}

// atNewest reports whether the newest of n replies has the undo button.
func (w *testWindow) atNewest(n int) func() bool {
	return func() bool {
		ids := w.replies()
		return len(ids) == n && !w.chat.session.Running() && w.undoRow() == ids[n-1]
	}
}

func (w *testWindow) hasFile(name, want string) {
	w.t.Helper()
	got, err := os.ReadFile(filepath.Join(w.chat.session.Workspace(), name))
	if want == "" && os.IsNotExist(err) {
		return
	}
	if err != nil || string(got) != want {
		w.t.Errorf("%s has %q, %v, want %q", name, got, err, want)
	}
}

func TestCopyIcons(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t, provider.Response{Text: "It is **blue**."})
	w.show(session)
	w.submit("What color is zorp?")
	w.wait("reply", func() bool { return !session.Running() && len(w.replies()) == 1 && !w.chat.prompt.Busy() })
	for _, row := range w.chat.chat.Rows() {
		names := map[state.Kind][2]string{
			state.Goal: {"Copy your message", "What color is zorp?"}, state.Reply: {"Copy the reply", "It is **blue**."},
		}
		want, ok := names[row.Kind]
		if !ok {
			continue
		}
		if text, name := w.widget(row.ID+"-copy").Text, w.nameOf(row.ID+"-copy"); text != "" || name != want[0] {
			t.Errorf("the copy button of the %s has the text %q and the name %q", row.Kind, text, name)
		}
		w.click(row.ID + "-copy")
		if w.clipboard.text != want[1] {
			t.Errorf("copied %q, want %q", w.clipboard.text, want[1])
		}
	}
	w.chat.work.Wait()
	w.layout()
	if at := w.undoRow(); at != "" {
		t.Errorf("%s has an undo button, but nothing changed", at)
	}
}

func TestUndoFromTheChat(t *testing.T) {
	w := open(t, Options{})
	session := passingSession(t, scripted.New([]provider.Response{
		makes(t, "one.zz", "1\n"), {Text: "Wrote one."}, makes(t, "two.zz", "2\n"), {Text: "Wrote two."}, {Text: "Just talk."},
	}))
	w.show(session)
	w.submit("write one")
	w.wait("undo at the first reply", w.atNewest(1))
	w.submit("write two")
	w.wait("undo at the second reply", w.atNewest(2))

	if name := w.nameOf("undo-open"); w.widget("undo-open").Text != "" || name != "Undo last change" {
		t.Errorf("the undo button has the name %q", name)
	}
	w.click("undo-open")
	if text := w.text(); !w.widget("undo-popover").Open || !strings.Contains(text, "This undoes only the last change, to two.zz.") {
		t.Fatalf("the popover does not name the file:\n%s", text)
	}
	w.keys(fluidui.KeyEscape)
	if w.widget("undo-popover").Open {
		t.Error("Escape does not close the popover")
	}
	w.click("undo-open")
	w.ui.PointerDown(5, 5)
	w.ui.PointerUp(5, 5)
	w.layout()
	if w.widget("undo-popover").Open {
		t.Error("a click elsewhere does not close the popover")
	}
	w.hasFile("two.zz", "2\n")

	w.openChanges(sessionView)
	w.click("undo-open")
	w.click("undo-confirm")
	w.wait("undo", w.shows("Undid changes to two.zz"))
	w.hasFile("two.zz", "")
	w.hasFile("one.zz", "1\n")
	if said := w.changes().said.Get(); !strings.Contains(said, "Undid changes to two.zz") {
		t.Errorf("the Changes tab says %q", said)
	}
	w.wait("undo of the change before", w.atNewest(2))
	w.submit("talk")
	w.wait("undo at a reply without changes", w.atNewest(3))
	w.click("undo-open")
	w.click("undo-confirm")
	w.wait("second undo", w.shows("Undid changes to one.zz"))
	w.hasFile("one.zz", "")
	w.chat.work.Wait()
	w.layout()
	if at := w.undoRow(); at != "" {
		t.Errorf("%s has an undo button, but nothing is left", at)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestNoUndoInTheChatWhileAGoalRuns(t *testing.T) {
	w := open(t, Options{})
	left := new(atomic.Int32)
	left.Store(2)
	session := passingSession(t, endlessAfter{scripted.New([]provider.Response{makes(t, "one.zz", "1\n"), {Text: "Wrote one."}}), left})
	w.show(session)
	w.submit("write one")
	w.wait("undo", w.atNewest(1))
	w.click("undo-open")
	w.submit("think forever")
	w.wait("goal", session.Running)
	w.wait("button to go", func() bool { return w.undoRow() == "" })
	session.Cancel()
	w.wait("end", func() bool { return !session.Running() && !w.chat.prompt.Busy() })
	w.chat.undo.look()
	w.wait("look", func() bool { return w.chat.undo.next != "" })
	if at := w.undoRow(); at != "" {
		t.Errorf("the last goal has no reply, but %s has an undo button", at)
	}
}

func TestUndoInTheChatIsRefused(t *testing.T) {
	w := open(t, Options{})
	session := passingSession(t, scripted.New([]provider.Response{makes(t, "one.zz", "1\n"), {Text: "Wrote one."}}))
	w.show(session)
	w.submit("write one")
	w.wait("undo", w.atNewest(1))
	other := app.NewSession(app.SessionOptions{
		Workspace: session.Workspace(), Version: "test", Trusted: true,
		Connection: app.Connection{Provider: endless{scripted.New(nil)}, Manifest: session.Connection().Manifest},
	})
	t.Cleanup(other.Close)
	if err := other.Send("Paint it blue"); err != nil {
		t.Fatal(err)
	}
	w.click("undo-open")
	w.click("undo-confirm")
	w.wait("refusal", w.shows("Undo failed: the session “Paint it blue” is working in"))
	w.hasFile("one.zz", "1\n")
	w.wait("undo again", w.atNewest(1))
}

func TestUndoAfterReopening(t *testing.T) {
	w := open(t, Options{})
	session := passingSession(t, scripted.New([]provider.Response{makes(t, "one.zz", "1\n"), {Text: "Wrote one."}}))
	w.show(session)
	w.submit("write one")
	w.wait("undo", w.atNewest(1))
	reopen := func() *app.Session {
		t.Helper()
		id, past, err := app.LoadPast(session.Workspace(), session.ID())
		if err != nil {
			t.Fatal(err)
		}
		return app.NewSession(app.SessionOptions{
			Workspace: session.Workspace(), ID: id, Past: &past, Version: "test", Trusted: true, Connection: session.Connection(),
		})
	}
	w.show(reopen())
	w.wait("undo after reopening", w.atNewest(1))
	w.click("undo-open")
	w.click("undo-confirm")
	w.wait("undo", w.shows("Undid changes to one.zz"))
	w.hasFile("one.zz", "")
	w.show(reopen())
	w.chat.work.Wait()
	w.layout()
	if at := w.undoRow(); at != "" {
		t.Errorf("%s has an undo button, but nothing is left", at)
	}
}

func TestUndoReturnsWithItsMessage(t *testing.T) {
	w := open(t, Options{})
	session := passingSession(t, scripted.New([]provider.Response{makes(t, "one.zz", "1\n"), {Text: "Wrote one."}}))
	w.show(session)
	w.submit("write one")
	w.wait("undo", w.atNewest(1))
	w.chat.rebuild()
	w.layout()
	w.click("undo-open")
	if !w.widget("undo-popover").Open {
		t.Error("the popover does not open after the messages were loaded again")
	}
}
