package ui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/recent"
	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

const (
	zorpPage = ".muxon/mockups/zorp/index.html"
	quuxPage = ".muxon/mockups/quux/index.html"
)

// mocksUp are the replies of a model that writes a page for each path, shows it and ends.
func mocksUp(t *testing.T, paths ...string) []provider.Response {
	t.Helper()
	var replies []provider.Response
	for _, path := range paths {
		replies = append(replies,
			calling(t, "write", map[string]string{"path": path, "content": "<p>" + path}),
			calling(t, "preview", map[string]string{"path": path}))
	}
	return append(replies, provider.Response{Text: "There it is."})
}

// sketching returns a session whose model gives those replies.
func sketching(t *testing.T, replies ...provider.Response) *app.Session {
	t.Helper()
	session := newSession(t, scripted.New(replies))
	write(t, session.Workspace(), "muxon.toml", quickCheck)
	return session
}

// openSketching returns a window with such a session and the system that draws its pages.
func openSketching(t *testing.T, replies ...provider.Response) (*testWindow, *systemView) {
	t.Helper()
	w := open(t, Options{})
	w.show(sketching(t, replies...))
	w.layout()
	return w, &systemView{w: w}
}

// ends waits until so many goals ended in the open chat.
func (w *testWindow) ends(goals int) {
	w.t.Helper()
	w.wait(fmt.Sprintf("end of goal %d", goals), func() bool { return len(w.rowsOf(state.End)) == goals && !w.chat.prompt.Busy() })
}

func (w *testWindow) rowsOf(kind state.Kind) []*state.Row {
	return slices.DeleteFunc(slices.Clone(w.chat.chat.Rows()), func(row *state.Row) bool { return row.Kind != kind })
}

// pageLine is the ID of the button in the last line of a page.
func (w *testWindow) pageLine(path string) string {
	w.t.Helper()
	for _, row := range slices.Backward(w.rowsOf(state.Page)) {
		if row.Text == path {
			return row.ID + "-show"
		}
	}
	w.t.Fatalf("the chat has no line for %s", path)
	return ""
}

// showsFile waits until the view on the screen has the page of a session with that file. It
// returns the address.
func (s *systemView) showsFile(path string) string {
	s.w.t.Helper()
	s.until("page "+path, func() bool { return strings.Contains(s.page, "<iframe") && strings.Contains(s.page, path) })
	address := s.shown().Props.URL
	answer, err := http.Get(address + "files/" + filepath.Base(path)) //nolint:gosec // G107: the server of the session
	if err != nil {
		s.w.t.Fatal(err)
	}
	defer answer.Body.Close()
	if body, err := io.ReadAll(answer.Body); err != nil || !strings.Contains(string(body), "<p>"+path) {
		s.w.t.Errorf("the page has %q, %v", body, err)
	}
	if got := s.w.addressField(); got != address {
		s.w.t.Errorf("the address field shows %q, want %q", got, address)
	}
	return address
}

// turnedTo is the name of the tab that the panel is at.
func (w *testWindow) turnedTo() string {
	name, _ := w.panel.at.label()
	return name
}

func TestPageOpensThePanel(t *testing.T) {
	w, system := openSketching(t, mocksUp(t, zorpPage)...)
	w.submit("Mock up the zorp page")
	w.typeText("my dr")
	system.showsFile(zorpPage)
	w.typeText("aft")
	w.drafting("my draft")
	w.ends(1)
	w.drafting("my draft")
	if w.turnedTo() != "Browser" || !w.panel.pressed.Get() {
		t.Errorf("the panel is at %s, open: %t", w.turnedTo(), w.panel.pressed.Get())
	}
	w.expect("with the page", 1040-divider-panelWish, panelWish)
	if last, err := recent.LastPanel(); err != nil || last.Open {
		t.Errorf("the page of the model decides how muxon starts: %+v, %v", last, err)
	}
	if lines := w.rowsOf(state.Page); len(lines) != 1 || lines[0].Text != zorpPage {
		t.Errorf("the chat has the lines %+v", lines)
	}
	if frame := system.shown(); !frame.Props.JavaScript || len(frame.Props.AllowedOrigins) != 1 || !strings.HasPrefix(frame.Props.URL, frame.Props.AllowedOrigins[0]+"/") {
		t.Errorf("the page may lead to %v", frame.Props.AllowedOrigins)
	}
	names := map[string]string{}
	for _, node := range w.ui.AccessibilityTree() {
		names[node.WidgetID] = node.Name
	}
	if got := names[w.pageLine(zorpPage)]; got != "Show the page "+zorpPage {
		t.Errorf("the button in the chat is called %q", got)
	}
	if got := names[w.browser().served.id]; got != "Web page" {
		t.Errorf("the page is called %q", got)
	}
	w.noProblems()
}

func TestPageWhileThePanelIsAtAnotherTab(t *testing.T) {
	for _, tab := range []string{"Changes", "Files"} {
		t.Run(tab, func(t *testing.T) {
			w, system := openSketching(t, mocksUp(t, zorpPage)...)
			w.click("panel-toggle")
			w.layout()
			w.turnToTab(tab)
			if err := w.chat.prompt.Focus(); err != nil {
				t.Fatal(err)
			}
			w.submit("Mock up the zorp page")
			w.typeText("my dr")
			system.showsFile(zorpPage)
			w.typeText("aft")
			w.drafting("my draft")
			w.ends(1)
			w.noProblems()
		})
	}
}

func TestPageWhileTheUserTypesInATerminal(t *testing.T) {
	session := sketching(t, mocksUp(t, zorpPage)...)
	w := openTerminals(t, session)
	system := &systemView{w: w.testWindow}
	w.turnTo("Terminal")
	terminal := w.at().id
	w.submit("Mock up the zorp page")
	if !w.ui.FocusWidget(terminal) {
		t.Fatal("the terminal does not take the focus")
	}
	w.ends(1)
	system.draw()
	if w.turnedTo() != "Terminal" || w.ui.Focused() != terminal || system.made != 0 {
		t.Errorf("the panel is at %s, and the focus on %q", w.turnedTo(), w.ui.Focused())
	}
	w.click(w.pageLine(zorpPage))
	system.showsFile(zorpPage)
	w.turnTo("Terminal")
	system.until("end of the page", func() bool { return system.page == "" })
	w.turnTo("Browser")
	system.showsFile(zorpPage)
	w.expectNoProblems()
}

func TestPageWhileTheUserReadsAProcess(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "lines", "")
	t.Setenv(backgroundKey, filepath.Join(dir, "lines"))
	session := sketching(t, append([]provider.Response{
		calling(t, "process", map[string]any{"action": "start", "name": "web", "argv": []string{os.Args[0], "-test.run=^TestBackgroundProgram$"}}),
		{Text: "It runs."},
	}, mocksUp(t, zorpPage)...)...)
	w := openTerminals(t, session)
	system := &systemView{w: w.testWindow}
	w.runGoal()
	w.click("status-running")
	w.layout()
	process := w.at()
	w.submit("Mock up the zorp page")
	if process.proc == nil || !w.ui.FocusWidget(process.id) {
		t.Fatalf("%q does not take the focus as a process", process.name())
	}
	w.ends(2)
	system.showsFile(zorpPage)
	if w.turnedTo() != "Browser" {
		t.Errorf("the panel is at %s", w.turnedTo())
	}
	w.expectNoProblems()
}

func TestPageInANarrowWindow(t *testing.T) {
	w, system := openSketching(t, mocksUp(t, zorpPage)...)
	w.resize(minWindow)
	const space = minWindow - sidebarWidth
	w.submit("Mock up the zorp page")
	w.typeText("my draft")
	w.ends(1)
	system.draw()
	w.expect("a page of the model", space, 0)
	w.drafting("my draft")
	if system.made != 0 {
		t.Error("the page was loaded while nobody saw it")
	}

	w.click(w.pageLine(zorpPage))
	system.showsFile(zorpPage)
	w.expect("the line in the chat", 0, space)
	w.click("panel-toggle")
	w.layout()
	w.expect("back to the chat", space, 0)
	if got := w.chat.prompt.Value(); got != "my draft" {
		t.Errorf("the prompt has %q", got)
	}
	w.resize(1280)
	w.click(w.pageLine(zorpPage))
	system.showsFile(zorpPage)
	w.expect("a wide window", 1040-divider-panelWish, panelWish)
	w.noProblems()
}

func TestPageWhileTheWindowIsNarrowShowsOnceItIsWide(t *testing.T) {
	w, system := openSketching(t, mocksUp(t, zorpPage)...)
	w.resize(minWindow)
	w.submit("Mock up the zorp page")
	w.ends(1)
	w.resize(1280)
	system.showsFile(zorpPage)
	w.noProblems()
}

func TestPageBehindTheSettings(t *testing.T) {
	useHome(t, zorp("http://localhost:1"))
	w, system := openSketching(t, mocksUp(t, zorpPage)...)
	w.settings.show()
	w.ready()
	w.settings.turnTo(page{provider: "zorp"})
	w.layout()
	w.fill("settings-key", "quu")
	if err := w.chat.session.Send("Mock up the zorp page"); err != nil {
		t.Fatal(err)
	}
	w.ends(1)
	system.draw()
	w.typeText("x")
	if got := w.widget("settings-key").Text; got != "quux" || w.ui.Focused() != "settings-key" || system.made != 0 {
		t.Errorf("the key is %q, the focus on %q, and there are %d pages", got, w.ui.Focused(), system.made)
	}
	w.click("settings-close")
	system.showsFile(zorpPage)
	w.noProblems()
}

func TestSamePageTwice(t *testing.T) {
	again := func() provider.Response { return calling(t, "preview", map[string]string{"path": zorpPage}) }
	replies := append(mocksUp(t, zorpPage)[:2], again(), provider.Response{Text: "There it is."}, again(), provider.Response{Text: "Changed."}, again(), provider.Response{Text: "And again."})
	w, system := openSketching(t, replies...)
	w.submit("Mock up the zorp page")
	first := system.showsFile(zorpPage)
	w.ends(1)
	if lines := w.rowsOf(state.Page); len(lines) != 1 {
		t.Errorf("one goal has %d lines for one page", len(lines))
	}
	loads := w.browser().served.loads
	w.submit("Make it bigger")
	w.ends(2)
	if second := system.showsFile(zorpPage); second != first || system.made != 1 || w.browser().served.loads != loads {
		t.Errorf("the page was at %s and is at %s, after %d web views", first, second, system.made)
	}
	if lines := w.rowsOf(state.Page); len(lines) != 2 || w.enabled("browser-back") || w.enabled("browser-next") {
		t.Errorf("two goals have %d lines, and there is another address", len(lines))
	}

	address, _ := server(t, "zorp", "127.0.0.1:0")
	w.visit(address)
	system.shows("zorp / 1")
	w.submit("And now?")
	w.ends(3)
	system.showsFile(zorpPage)
	w.click(w.pageLine(zorpPage))
	system.until("the page to load again", func() bool { return w.browser().served.loads > loads+1 })
	system.showsFile(zorpPage)
	w.noProblems()
}

func TestTheUsersOwnPageStays(t *testing.T) {
	w, system := openSketching(t, mocksUp(t, zorpPage, quuxPage)...)
	w.click("panel-toggle")
	w.layout()
	w.turnToTab("Browser")
	one, _ := server(t, "zorp", "127.0.0.1:0")
	two, _ := server(t, "quux", "127.0.0.1:0")
	w.visit(one)
	system.shows("zorp / 1")
	w.visit(two)
	system.shows("quux / 1")
	own := w.browser().own.id
	w.click("browser-back")
	system.shows("zorp / 2")

	w.submit("Mock up both pages")
	w.ends(1)
	system.showsFile(quuxPage)
	if frame := system.shown(); len(frame.Props.AllowedOrigins) != 1 || strings.Contains(frame.Props.AllowedOrigins[0], one) {
		t.Errorf("the page of the model may lead to %v", frame.Props.AllowedOrigins)
	}
	w.click("browser-back")
	system.showsFile(zorpPage)
	w.click("browser-back")
	system.shows("zorp / 3")
	if frame := system.shown(); frame.ID != own || !slices.Contains(frame.Props.AllowedOrigins, "http://"+two) || len(frame.Props.AllowedOrigins) != 2 {
		t.Errorf("the page of the user is in %s and may lead to %v", frame.ID, frame.Props.AllowedOrigins)
	}
	for _, next := range []func(){
		func() { system.showsFile(zorpPage) }, func() { system.showsFile(quuxPage) }, func() { system.shows("quux / 2") },
	} {
		w.click("browser-next")
		next()
	}
	if w.enabled("browser-next") {
		t.Error("there is an address after the last one")
	}
	w.noProblems()
}

func TestPageWhileTheUserTypesAnAddress(t *testing.T) {
	w, system := openSketching(t, mocksUp(t, zorpPage)...)
	w.click("panel-toggle")
	w.layout()
	w.turnToTab("Browser")
	w.submit("Mock up the zorp page")
	if err := w.ui.Focus("browser-address"); err != nil {
		t.Fatal(err)
	}
	address, _ := server(t, "zorp", "127.0.0.1:0")
	w.typeText(address[:5])
	w.ends(1)
	system.until("page", func() bool { return strings.Contains(system.page, "<iframe") })
	w.typeText(address[5:])
	if got := w.addressField(); got != address || w.ui.Focused() != "browser-address" {
		t.Errorf("the address field has %q, and the focus is on %q", got, w.ui.Focused())
	}
	w.pressKey(fluidui.KeyEnter, fluidui.Modifiers{})
	system.shows("zorp / 1")
	w.click("browser-back")
	system.showsFile(zorpPage)
	w.noProblems()
}

func TestPageOfASessionInTheBackground(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	w, system := openSketching(t, mocksUp(t, zorpPage)...)
	first := w.chat.session
	if err := first.Send("Mock up the zorp page"); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(30 * time.Second); first.Running(); time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("the goal did not end")
		}
	}
	if _, ok := first.LastPreview(); !ok {
		t.Fatal("the session has no page")
	}
	w.show(sketching(t))
	system.draw()
	if w.panel.side != 0 || system.made != 0 || w.browser().hasAddress.Get() || len(w.rowsOf(state.Page)) != 0 {
		t.Errorf("another session shows the page: panel %v, %d pages, address %q", w.panel.side, system.made, w.addressField())
	}
	w.drafting("")

	w.show(resume(t, first))
	system.draw()
	if w.panel.side != 0 {
		t.Error("the page takes the screen when the user comes back to the session")
	}
	w.click("panel-toggle")
	w.layout()
	w.turnToTab("Browser")
	system.showsFile(zorpPage)
	w.noProblems()
}

// resume opens a session again as after a restart of the app.
func resume(t *testing.T, session *app.Session) *app.Session {
	t.Helper()
	session.Close()
	id, past, err := app.LoadPast(session.Workspace(), session.ID())
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	return app.NewSession(app.SessionOptions{
		Workspace: session.Workspace(), ID: id, Past: &past, Version: "test", Trusted: true, Connection: app.Connection{Manifest: manifest},
	})
}

func TestPageOfAResumedSession(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	w, system := openSketching(t, mocksUp(t, zorpPage, quuxPage)...)
	first := w.chat.session
	w.submit("Mock up both pages")
	w.ends(1)
	old := system.showsFile(quuxPage)

	w.show(resume(t, first))
	now := system.showsFile(quuxPage)
	if now == old {
		t.Errorf("the page is still at %s", now)
	}
	if w.enabled("browser-back") || w.enabled("browser-next") {
		t.Error("an address of the closed session is still there")
	}
	if lines := w.rowsOf(state.Page); len(lines) != 2 {
		t.Errorf("the chat has %d lines for two pages", len(lines))
	}
	w.click(w.pageLine(zorpPage))
	system.showsFile(zorpPage)
	w.click("browser-back")
	system.showsFile(quuxPage)
	w.noProblems()

	for _, page := range []string{zorpPage, quuxPage} {
		if err := os.Remove(filepath.Join(first.Workspace(), filepath.FromSlash(page))); err != nil {
			t.Fatal(err)
		}
	}
	w.click(w.pageLine(zorpPage))
	w.wait("error", func() bool { return len(w.problems()) == 1 })
	if got := w.problems()[0]; !strings.Contains(got, "Show the page") || !strings.Contains(got, zorpPage) {
		t.Errorf("a page that is gone: %q", got)
	}
}

func TestPageOfAnotherSessionOrProject(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	w, system := openSketching(t, mocksUp(t, zorpPage)...)
	first := w.chat.session
	address, _ := server(t, "zorp", "127.0.0.1:0")
	w.click("panel-toggle")
	w.layout()
	w.turnToTab("Browser")
	w.visit(address)
	system.shows("zorp / 1")
	own := w.browser().own.id
	w.submit("Mock up the zorp page")
	w.ends(1)
	system.showsFile(zorpPage)

	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	w.show(app.NewSession(app.SessionOptions{Workspace: first.Workspace(), Trusted: true, Connection: app.Connection{Manifest: manifest}}))
	system.shows("zorp / 2")
	if w.browser().own.id != own || w.enabled("browser-back") || w.enabled("browser-next") {
		t.Error("another session of the project has a page of the first, or lost the cookies of the user")
	}
	w.show(newSession(t, nil))
	system.draw()
	if len(w.ui.SystemWebViews()) != 0 || w.addressField() != "" {
		t.Errorf("another project starts at %q", w.addressField())
	}
	w.show(resume(t, first))
	system.showsFile(zorpPage)
	w.click("browser-back")
	system.shows("zorp / 3")
	w.noProblems()
}

func TestPageInASystemWithoutAWebView(t *testing.T) {
	w, system := openSketching(t, mocksUp(t, zorpPage)...)
	system.broken = errors.New("WebKitGTK is not installed")
	w.submit("Mock up the zorp page")
	w.typeText("my draft")
	system.until("message", w.browser().hasNotice.Get)
	w.ends(1)
	w.drafting("my draft")
	if got := w.browser().notice.Get(); !strings.Contains(got, "WebKitGTK is not installed") || !strings.Contains(got, "in your own browser") || strings.Contains(got, "muxon chose") {
		t.Errorf("the tab says %q", got)
	}
	var opened string
	w.openURL = func(address string) error { opened = address; return nil }
	w.click("browser-outside")
	if page, _ := w.chat.session.LastPreview(); opened != page.URL {
		t.Errorf("opened %q outside", opened)
	}
}

func TestAddressOfAPageStaysOutOfTheLog(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })
	w, system := openSketching(t, mocksUp(t, zorpPage)...)
	w.submit("Mock up the zorp page")
	address := system.showsFile(zorpPage)
	w.ends(1)
	w.openURL = func(address string) error { return fmt.Errorf("no browser for %s", address) }
	w.click("browser-outside")
	system.shown().Props.OnError(fmt.Errorf("no answer from %s", address))
	w.layout()
	parts := strings.Split(strings.Trim(address, "/"), "/")
	secret := parts[len(parts)-1]
	if len(secret) < 20 || strings.Contains(log.String(), secret) || strings.Contains(strings.Join(w.problems(), "\n"), secret) {
		t.Errorf("the secret %q was reported: %s %v", secret, log.String(), w.problems())
	}
}
