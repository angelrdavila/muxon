package ui

import (
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/testutil/testsession"
)

func TestMain(m *testing.M) { testsession.Run(m) }

var screen = fluidui.Rect{W: 1280, H: 820}

type memoryClipboard struct{ text string }

func (c *memoryClipboard) ReadText() (string, error)   { return c.text, nil }
func (c *memoryClipboard) WriteText(text string) error { c.text = text; return nil }

// testWindow is a window without a screen, and what it told the user.
type testWindow struct {
	*Window
	t         *testing.T
	clipboard *memoryClipboard
	screen    fluidui.Rect

	mu     sync.Mutex
	errors []string
}

func (w *testWindow) failed(failure *fluidui.ActionError) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.errors = append(w.errors, failure.Error())
	return true
}

// problems is what the window told the user that went wrong.
func (w *testWindow) problems() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.errors)
}

func open(t *testing.T, opt Options) *testWindow {
	t.Helper()
	return openWindow(t, NewWindow(opt))
}

func openWindow(t *testing.T, window *Window) *testWindow {
	t.Helper()
	check := watchUIThread(t)
	w := &testWindow{Window: window, t: t, clipboard: &memoryClipboard{}, screen: screen}
	w.openURL = func(string) error { return errors.New("no browser in tests") }
	ui := fluidui.NewUI()
	ui.Clipboard = w.clipboard
	ui.OnActionError = w.failed
	full := fluidui.Percent(100)
	if err := ui.AddTree(w.content().Width(full).Height(full)); err != nil {
		t.Fatal(err)
	}
	w.attach(ui)
	t.Cleanup(func() {
		w.close()
		check()
		if err := recent.SavePanel(recent.Panel{}); err != nil {
			t.Error(err)
		}
	})
	w.layout()
	return w
}

// show shows a session, and closes it before the test removes its folder.
func (w *testWindow) show(session *app.Session) {
	w.Window.show(session)
	w.t.Cleanup(w.chat.close)
}

// layout does what the window does before each frame.
func (w *testWindow) layout() {
	w.t.Helper()
	w.ui.Flush()
	if err := w.ui.Layout(w.screen); err != nil {
		w.t.Fatal(err)
	}
}

// resize gives the window another width.
func (w *testWindow) resize(width float64) {
	w.t.Helper()
	w.screen.W = width
	w.layout()
	w.layout()
}

// wait draws frames until done, and fails after half a minute.
func (w *testWindow) wait(what string, done func() bool) {
	w.t.Helper()
	for end := time.Now().Add(30 * time.Second); !done(); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatalf("no %s after half a minute; the window shows:\n%s", what, w.text())
		}
		w.layout()
	}
	w.layout()
}

// text is what a screen reader can read in the window.
func (w *testWindow) text() string {
	var lines []string
	for _, node := range w.ui.AccessibilityTree() {
		text := node.Name + " " + node.Description
		if node.Text != nil {
			text += " " + node.Text.Value
			if node.Text.Content != nil {
				text += " " + node.Text.Content.Value()
			}
		}
		if text = strings.TrimSpace(text); text != "" {
			lines = append(lines, text)
		}
	}
	return strings.Join(lines, "\n")
}

// click presses a button the way a screen reader does, which needs no fonts.
func (w *testWindow) click(id string) {
	w.t.Helper()
	for _, node := range w.ui.AccessibilityTree() {
		if node.WidgetID == id && w.ui.PerformAccessibilityAction(node.ID, fluidui.AccessibilityActivate) {
			w.layout()
			return
		}
	}
	w.t.Fatalf("nothing to click at %s; the window shows:\n%s", id, w.text())
}

// clickNamed activates an accessible item with the given name, such as a menu action.
func (w *testWindow) clickNamed(name string) {
	w.t.Helper()
	for _, node := range w.ui.AccessibilityTree() {
		matches := node.Name == name || node.Description == name
		if node.Text != nil {
			matches = matches || node.Text.Value == name
			if node.Text.Content != nil {
				matches = matches || node.Text.Content.Value() == name
			}
		}
		if matches && w.ui.PerformAccessibilityAction(node.ID, fluidui.AccessibilityActivate) {
			w.layout()
			return
		}
	}
	w.t.Fatalf("nothing named %q to click; the window shows:\n%s", name, w.text())
}

// newSession returns a session in a copy of a project with a failing test.
func newSession(t *testing.T, p provider.Provider) *app.Session {
	t.Helper()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	return app.NewSession(app.SessionOptions{
		Workspace: testutil.CopyFixture(t, "go-failing-test"), Version: "test", Trusted: true,
		Connection: app.Connection{Provider: p, Manifest: manifest},
	})
}
