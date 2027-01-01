package ui

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// TestModelUsesThePage lets the model sign in on a page: the user is asked for the site
// once, no row shows the password, and the browser stays until the session ends.
func TestModelUsesThePage(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	_, left := testutil.TempFolder(t)
	page := testutil.NewLivePage(t, `<h1>Sign in</h1><label>Password <input type="password"></label><button>Go</button>`)
	w := open(t, Options{})
	session, _ := askingSession(t,
		calling(t, "browser", map[string]any{"action": "open", "url": page.URL}),
		calling(t, "browser", map[string]any{"action": "type", "ref": "e1", "text": "hunter2"}),
		provider.Response{Text: "Signed in."})
	w.show(session)
	w.layout()
	w.submit("sign in")
	row := w.request()
	if text := w.text(); !strings.Contains(text, "Open this site?") || !strings.Contains(text, page.URL) {
		t.Errorf("the card does not show the address:\n%s", text)
	}
	w.click(row + "-card::option:1")
	w.wait("end", func() bool { return !session.Running() && !w.chat.prompt.Busy() })
	text := w.text()
	for _, want := range []string{"Open " + page.URL, "Type into e1", `Typed into textbox "Password"`} {
		if !strings.Contains(text, want) {
			t.Errorf("the chat does not show %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "hunter2") {
		t.Errorf("the chat shows the password:\n%s", text)
	}
	if !page.Shown() {
		t.Error("the page is gone when the goal is over")
	}
	w.show(newSession(t, nil))
	w.closing.Wait()
	if !page.Shown() || w.find(target{folder: session.Workspace(), session: session.ID()}) == nil {
		t.Error("the page is gone after leaving the session")
	}
	w.end(w.live[0], nil)
	w.closing.Wait()
	if page.Shown() || len(left()) > 0 {
		t.Errorf("after the end of the session the page is still shown, or files are left: %v", left())
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

// TestRowHidesTypedText checks the opened row, whose text no screen reader can read.
func TestRowHidesTypedText(t *testing.T) {
	call, _ := app.DescribeTool(director.ToolActivity{Name: "browser", Args: json.RawMessage(`{"action":"type","ref":"e1","text":"hunter2"}`)})
	if got, want := callProps(call).Input, "action: type\nref: e1\ntext: (not shown)"; got != want {
		t.Errorf("the row shows %q, want %q", got, want)
	}
}
