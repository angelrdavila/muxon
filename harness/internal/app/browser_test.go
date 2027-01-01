package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// browse lets the model use the browser once in a goal, and returns what it got. Sites are
// allowed for the session.
func browse(t *testing.T, s *Session, events <-chan Event, args map[string]any) ToolActivity {
	t.Helper()
	if err := send(t, s, "use the page", scripted.New([]provider.Response{toolCall(t, "browser", args), {Text: "Seen."}})); err != nil {
		t.Fatal(err)
	}
	var got ToolActivity
	until(t, events, func(ev Event) bool {
		switch ev := ev.(type) {
		case SiteAsked:
			if err := s.Decide(ev.ID, tools.Answer{Decision: tools.AllowSession}); err != nil {
				t.Error(err)
			}
		case ToolActivity:
			if ev.Done {
				got = ev
			}
		}
		return isKind[GoalFinished](ev)
	})
	return got
}

func TestBrowserStaysOverGoals(t *testing.T) {
	t.Parallel()
	testutil.NeedBrowser(t, browser.Find)
	for name, during := range map[string]bool{"closed between goals": false, "closed during a call": true} {
		t.Run(name, func(t *testing.T) {
			_, left := testutil.TempFolder(t)
			page := testutil.NewLivePage(t, "<h1>Hello</h1>")
			s := testSession(t)
			events := watch(t, s)
			if act := browse(t, s, events, map[string]any{"action": "open", "url": page.URL}); !act.OK {
				t.Fatalf("open: %s", act.Output)
			}

			waits := scripted.New([]provider.Response{toolCall(t, "browser", map[string]any{"action": "wait", "text": "zorp"})})
			wait := func() {
				t.Helper()
				if err := send(t, s, "wait", waits); err != nil {
					t.Fatal(err)
				}
				until(t, events, isKind[ToolActivity])
			}
			wait()
			s.Cancel()
			if done := finished(t, events); done.Outcome.State != director.StateCancelled {
				t.Fatalf("outcome = %+v, want cancelled", done.Outcome)
			}
			if act := browse(t, s, events, map[string]any{"action": "read"}); !act.OK || !strings.Contains(act.Output, `heading "Hello"`) || !page.Shown() {
				t.Errorf("the page is gone after a goal was cancelled: %s", act.Output)
			}

			if during {
				waits = scripted.New([]provider.Response{toolCall(t, "browser", map[string]any{"action": "wait", "text": "zorp"})})
				wait()
			}
			began := time.Now()
			s.Close()
			if took := time.Since(began); took > 5*time.Second {
				t.Errorf("Close() took %s", took)
			}
			if page.Shown() || len(left()) > 0 {
				t.Errorf("after Close() the page is still shown, or files are left: %v", left())
			}
		})
	}
}

func TestClearKeepsTheBrowser(t *testing.T) {
	t.Parallel()
	testutil.NeedBrowser(t, browser.Find)
	_, left := testutil.TempFolder(t)
	page := testutil.NewLivePage(t, "<h1>Hello</h1>")
	s := testSession(t)
	events := watch(t, s)
	if act := browse(t, s, events, map[string]any{"action": "open", "url": page.URL}); !act.OK {
		t.Fatalf("open: %s", act.Output)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if act := browse(t, s, events, map[string]any{"action": "read"}); !act.OK || !strings.Contains(act.Output, `heading "Hello"`) {
		t.Errorf("read after Clear(): %s", act.Output)
	}
	s.Close()
	if page.Shown() || len(left()) > 0 {
		t.Errorf("after Close() the page is still shown, or files are left: %v", left())
	}
}

// TestCloseEndsThePageInTheBrowser closes a session whose browser shows a mock-up, and so
// keeps asking the preview server.
func TestCloseEndsThePageInTheBrowser(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	_, left := testutil.TempFolder(t)
	s, events := mockupSession(t)
	seen, _ := goal(t, s, events, "native", "Mock it up", nil, writeStep(zorpPage, "<h1>Zorp</h1>"), previewStep(zorpPage), step{text: "There."})
	page := opened(seen)[0]
	if err := os.Remove(filepath.Join(os.Getenv("MUXON_HOME"), "config.toml")); err != nil {
		t.Fatal(err)
	}
	if act := browse(t, s, events, map[string]any{"action": "open", "url": page.URL}); !act.OK || !strings.Contains(act.Output, `heading "Zorp"`) {
		t.Fatalf("open: %s", act.Output)
	}
	began := time.Now()
	s.Close()
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("Close() took %s", took)
	}
	if _, err := get(t, page.URL); err == nil || len(left()) > 0 {
		t.Errorf("after Close() the page is still served, or files are left: %v, %v", err, left())
	}
}

// TestSessionWithoutABrowser checks that only the browser tool fails where there is none,
// and that naming one helps at once.
func TestSessionWithoutABrowser(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	config := filepath.Join(home, "config.toml")
	if err := os.WriteFile(config, []byte("[browser]\npath = \"/zorp/browser\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	page := testutil.NewLivePage(t, "<h1>Hello</h1>")
	s := testSession(t)
	events := watch(t, s)
	open := map[string]any{"action": "open", "url": page.URL}
	act := browse(t, s, events, open)
	call, _ := DescribeTool(act.ToolActivity)
	if act.OK || !strings.Contains(call.Summary, "[browser] path in ~/.muxon/config.toml") {
		t.Errorf("open: %s", act.Output)
	}
	if err := send(t, s, "fix the failing test", scripted.New(scripted.FixtureFix())); err != nil {
		t.Fatal(err)
	}
	if done := finished(t, events); done.Outcome.Reason != "verified" {
		t.Errorf("the next goal ended as %+v", done.Outcome)
	}

	testutil.NeedBrowser(t, browser.Find)
	if err := os.Remove(config); err != nil {
		t.Fatal(err)
	}
	if act := browse(t, s, events, open); !act.OK {
		t.Errorf("open with a browser: %s", act.Output)
	}
}
