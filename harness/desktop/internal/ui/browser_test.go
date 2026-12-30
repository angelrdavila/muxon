package ui

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

// systemView stands in for the web views of the system, which tests don't have. It loads
// with a real request what the window tells it to show.
type systemView struct {
	w *testWindow
	// made counts the web views, and got is what each was given, oldest first.
	made int
	got  map[uint64][]string
	// page is what the view on the screen shows.
	page string
	// broken is the error of a system that can't make a web view.
	broken error
}

// draw draws a frame, and gives the views what the system would get after it.
func (s *systemView) draw() {
	s.w.t.Helper()
	s.w.layout()
	frames, last := s.w.ui.SystemWebViews(), s.got
	s.got = map[uint64][]string{}
	onScreen := 0
	for _, frame := range frames {
		id, visible := uint64(frame.Instance), len(frame.VisibleRegions) > 0
		got, known := last[id]
		if !known && !visible {
			continue
		}
		if !known {
			s.made++
		}
		content := frame.Props.URL + frame.Props.HTML
		isNew := len(got) == 0 || got[len(got)-1] != content
		if isNew {
			got = append(got, content)
		}
		s.got[id] = got
		if visible {
			onScreen++
		} else if frame.Props.HTML == "" && s.w.asking == 0 {
			s.w.t.Errorf("the page %s is not on the screen, but did not end", frame.ID)
		}
		if isNew && (visible || frame.Props.HTML == "") {
			s.load(frame)
		}
	}
	if onScreen > 1 {
		s.w.t.Errorf("there are %d web views on the screen", onScreen)
	}
	if onScreen == 0 && s.w.asking == 0 {
		s.page = ""
	}
}

func (s *systemView) load(frame fluidui.SystemWebViewFrame) {
	s.page = ""
	switch {
	case s.broken != nil:
		frame.Props.OnError(s.broken)
	case frame.Props.HTML == "":
		answer, err := http.Get(frame.Props.URL)
		if err != nil {
			frame.Props.OnError(errors.New("Could not connect to the server."))
			return
		}
		var body bytes.Buffer
		_, err = body.ReadFrom(answer.Body)
		if err = errors.Join(err, answer.Body.Close()); err != nil {
			s.w.t.Error(err)
		}
		s.page = body.String()
	}
}

// shown is the web view on the screen.
func (s *systemView) shown() fluidui.SystemWebViewFrame {
	s.w.t.Helper()
	for _, frame := range s.w.ui.SystemWebViews() {
		if len(frame.VisibleRegions) > 0 {
			return frame
		}
	}
	s.w.t.Fatal("no web view is on the screen")
	return fluidui.SystemWebViewFrame{}
}

func (s *systemView) until(what string, done func() bool) {
	s.w.t.Helper()
	s.w.wait(what, func() bool { s.draw(); return done() })
}

func (s *systemView) shows(page string) {
	s.w.t.Helper()
	s.until("page "+page, func() bool { return s.page == page })
}

func (w *testWindow) browser() *browserTab {
	w.t.Helper()
	for _, tab := range w.panel.tabs {
		if browser, ok := tab.(*browserTab); ok {
			return browser
		}
	}
	w.t.Fatal("the panel has no browser")
	return nil
}

// openBrowser returns a window with the browser on the screen.
func openBrowser(t *testing.T) (*testWindow, *systemView) {
	t.Helper()
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.click("panel-toggle")
	w.layout()
	w.turnToTab("Browser")
	return w, &systemView{w: w}
}

func (w *testWindow) turnToTab(name string) {
	w.t.Helper()
	if err := w.ui.SetTabsValue("panel-tabs", name); err != nil {
		w.t.Fatal(err)
	}
	w.layout()
	w.layout()
}

// visit types an address and presses Enter.
func (w *testWindow) visit(address string) {
	w.t.Helper()
	if err := w.ui.Focus("browser-address"); err != nil {
		w.t.Fatal(err)
	}
	w.pressKey(fluidui.KeyA, fluidui.Modifiers{Control: true})
	w.pressKey(fluidui.KeyA, fluidui.Modifiers{Meta: true})
	w.ui.TextInput(address)
	w.pressKey(fluidui.KeyEnter, fluidui.Modifiers{})
}

// addressField is the text that the user sees in the address field.
func (w *testWindow) addressField() string { return w.widget("browser-address").Text }

func (w *testWindow) enabled(id string) bool {
	w.t.Helper()
	return !w.widget(id).Disabled
}

// server answers with its name, the path and how often it was asked. It stops with the test.
func server(t *testing.T, name, at string) (address string, asked *[]string) {
	t.Helper()
	listener, err := net.Listen("tcp", at)
	if err != nil {
		t.Fatal(err)
	}
	asked = new([]string)
	s := &http.Server{Handler: http.HandlerFunc(func(out http.ResponseWriter, in *http.Request) {
		*asked = append(*asked, in.URL.String())
		fmt.Fprintf(out, "%s %s %d", name, in.URL.Path, len(*asked))
	})}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if err := s.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	}()
	t.Cleanup(func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
		<-done
	})
	return listener.Addr().String(), asked
}

func TestNothingLoadsBeforeAnAddress(t *testing.T) {
	w, system := openBrowser(t)
	system.draw()
	if len(w.ui.SystemWebViews()) != 0 {
		t.Error("there is a web view before the user entered an address")
	}
	if text := w.text(); !strings.Contains(text, "Look at a web page") {
		t.Errorf("the empty tab shows:\n%s", text)
	}
	for _, id := range []string{"browser-back", "browser-next", "browser-load"} {
		if w.enabled(id) {
			t.Errorf("%s can be pressed", id)
		}
	}
	for typed, want := range map[string]string{
		"file:///etc/passwd":            "Muxon opens only http and https",
		"zorp://quux":                   "not zorp addresses",
		"how do I center a div":         "does not search the web",
		"http://me:hunter2@example.com": "user name or a password",
	} {
		w.visit(typed)
		if text := w.text(); !strings.Contains(strings.ToLower(text), strings.ToLower(want)) || strings.Contains(w.browser().notice.text.Get(), "hunter2") {
			t.Errorf("%q: the tab does not say %q:\n%s", typed, want, text)
		}
		if w.addressField() != typed || w.browser().notice.canRetry.Get() {
			t.Errorf("%q: the user can't correct the address %q", typed, w.addressField())
		}
	}
	if system.draw(); len(w.ui.SystemWebViews()) != 0 {
		t.Error("a refused address made a web view")
	}
	w.click("browser-hide-notice")
	if w.browser().notice.shown.Get() {
		t.Error("the message does not go away")
	}
}

func TestVisitPages(t *testing.T) {
	w, system := openBrowser(t)
	address, _ := server(t, "zorp", "127.0.0.1:0")
	w.visit(address + "/one")
	system.shows("zorp /one 1")
	if got, want := w.addressField(), "http://"+address+"/one"; got != want {
		t.Errorf("the address field shows %q, want %q", got, want)
	}
	frame := w.ui.SystemWebViews()[0]
	if !frame.Props.JavaScript || !slices.Equal(frame.Props.AllowedOrigins, []string{"http://" + address}) {
		t.Errorf("the page may lead to %v", frame.Props.AllowedOrigins)
	}
	w.click("browser-load")
	system.shows("zorp /one 2")
	w.visit(address + "/one")
	system.shows("zorp /one 3")
	w.visit(address + "/two")
	system.shows("zorp /two 4")
	if w.enabled("browser-next") || !w.enabled("browser-back") {
		t.Error("only the button for the previous address should work")
	}
	w.click("browser-back")
	system.shows("zorp /one 5")
	if got := w.addressField(); !strings.HasSuffix(got, "/one") {
		t.Errorf("after going back, the address field shows %q", got)
	}
	if !w.enabled("browser-next") || w.enabled("browser-back") {
		t.Error("only the button for the next address should work")
	}
	w.click("browser-next")
	system.shows("zorp /two 6")
	if system.made != 1 {
		t.Errorf("one site took %d web views, which loses its cookies", system.made)
	}

	other, _ := server(t, "quux", "127.0.0.1:0")
	w.visit(other)
	system.shows("quux / 1")
	if got := w.ui.SystemWebViews()[0].Props.AllowedOrigins; len(got) != 2 || system.made != 2 {
		t.Errorf("another site: %d web views, and the page may lead to %v", system.made, got)
	}
	w.click("browser-back")
	system.shows("zorp /two 7")
	if system.made != 2 {
		t.Error("going back to a known site made another web view")
	}
	if drawn := forgetRemoved(w.ui); drawn > 0 {
		t.Errorf("%d removed widgets are still remembered", drawn)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestServerThatIsDown(t *testing.T) {
	w, system := openBrowser(t)
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	w.visit(address)
	system.until("message", w.browser().notice.shown.Get)
	for _, want := range []string{"This page did not load: Could not connect to the server.\n", "muxon chose http,"} {
		if got := w.browser().notice.text.Get(); !strings.Contains(got, want) {
			t.Errorf("the tab does not say %q: %q", want, got)
		}
	}
	w.click("browser-retry")
	if w.browser().notice.shown.Get() {
		t.Error("the message stays while the page loads again")
	}
	system.until("message again", w.browser().notice.shown.Get)

	server(t, "zorp", address)
	w.click("browser-retry")
	system.shows("zorp / 1")
	if w.browser().notice.shown.Get() || system.made != 1 {
		t.Errorf("after %d web views the tab says %q", system.made, w.browser().notice.text.Get())
	}
}

func TestLateErrorOfAPage(t *testing.T) {
	w, system := openBrowser(t)
	first, _ := server(t, "zorp", "127.0.0.1:0")
	second, _ := server(t, "quux", "127.0.0.1:0")
	w.visit("http://" + first)
	system.shows("zorp / 1")
	fail := w.ui.SystemWebViews()[0].Props.OnError
	w.click("browser-load")
	fail(errors.New("stopped"))
	w.layout()
	if w.browser().notice.shown.Get() {
		t.Errorf("the end of the last page is an error: %q", w.browser().notice.text.Get())
	}
	system.shows("zorp / 2")
	fail(errors.New("broke\n"))
	w.layout()
	if got := w.browser().notice.text.Get(); !strings.HasPrefix(got, "This page did not load: broke.") || strings.Contains(got, "muxon chose") {
		t.Errorf("the tab says %q", got)
	}
	w.visit(second)
	system.shows("quux / 1")
	fail(errors.New("too late"))
	w.layout()
	if w.browser().notice.shown.Get() {
		t.Errorf("an earlier web view reports %q", w.browser().notice.text.Get())
	}
}

func TestPageEndsWhenItIsNotOnTheScreen(t *testing.T) {
	w, system := openBrowser(t)
	address, asked := server(t, "zorp", "127.0.0.1:0")
	times := 0
	expect := func(what string, leave, back func()) {
		t.Helper()
		times++
		system.shows(fmt.Sprintf("zorp / %d", times))
		leave()
		system.until("end of the page after "+what, func() bool { return system.page == "" })
		back()
		if times == 1 && len(*asked) != 1 {
			t.Errorf("%s: the page was loaded while nobody saw it", what)
		}
	}
	w.visit(address)
	expect("another tab", func() { w.turnToTab("Changes") }, func() { w.turnToTab("Browser") })
	expect("the settings", w.settings.show, func() { w.click("settings-close") })
	expect("closing the panel", func() { w.click("panel-toggle") }, func() { w.click("panel-toggle") })
	expect("a narrow window", func() { w.resize(minWindow) }, func() { w.resize(1280) })
	system.shows("zorp / 5")
	if system.made != 1 {
		t.Errorf("there were %d web views, so the cookies are lost", system.made)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestEveryProjectHasItsOwnPage(t *testing.T) {
	w, system := openBrowser(t)
	first := w.chat.session
	address, asked := server(t, "zorp", "127.0.0.1:0")
	w.visit(address + "/one")
	system.shows("zorp /one 1")
	w.panel.follow(w.chat)
	if system.draw(); system.made != 1 || len(*asked) != 1 {
		t.Error("the page was loaded again for the same project")
	}

	w.show(newSession(t, nil))
	if system.draw(); len(w.ui.SystemWebViews()) != 0 || w.addressField() != "" || !w.browser().isNew.Get() {
		t.Errorf("another project starts at %q", w.addressField())
	}
	w.visit(address + "/two")
	system.shows("zorp /two 2")
	if system.made != 2 || w.enabled("browser-back") {
		t.Error("the second project shares the web view or the history of the first")
	}

	w.turnToTab("Changes")
	w.show(first)
	w.layout()
	if len(w.ui.SystemWebViews()) != 0 {
		t.Error("the page of another project was made while nobody saw it")
	}
	w.turnToTab("Browser")
	system.shows("zorp /one 3")
	if system.made != 3 || !strings.HasSuffix(w.addressField(), "/one") {
		t.Errorf("the first project is at %q", w.addressField())
	}
}

func TestSystemWithoutAWebView(t *testing.T) {
	w, system := openBrowser(t)
	system.broken = errors.New("WebKitGTK is not installed")
	w.visit("example.com")
	system.until("message", w.browser().notice.shown.Get)
	if got := w.browser().notice.text.Get(); !strings.Contains(got, "WebKitGTK is not installed") {
		t.Errorf("the tab says %q", got)
	}
	var opened string
	w.openURL = func(address string) error { opened = address; return nil }
	w.click("browser-outside")
	if opened != "https://example.com/" {
		t.Errorf("opened %q outside", opened)
	}
}

func TestOpenOutside(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(before) })

	w, system := openBrowser(t)
	w.click("browser-outside")
	if got := w.browser().notice.text.Get(); !strings.Contains(got, "nter an address") {
		t.Errorf("without an address the tab says %q", got)
	}
	address, _ := server(t, "zorp", "127.0.0.1:0")
	w.visit(address + "/?token=hunter2")
	system.shows("zorp / 1")
	w.openURL = func(address string) error { return fmt.Errorf("no browser for %s", address) }
	w.click("browser-outside")
	if got := w.browser().notice.text.Get(); !strings.HasPrefix(got, "Your browser did not open:") {
		t.Errorf("the tab says %q", got)
	}
	w.ui.SystemWebViews()[0].Props.OnError(errors.New("no answer from ?token=hunter2"))
	w.layout()
	if strings.Contains(log.String(), "hunter2") || strings.Contains(strings.Join(w.problems(), "\n"), "hunter2") {
		t.Errorf("a secret of the address was reported: %s %v", log.String(), w.problems())
	}
}

func TestWhatIsAboveThePage(t *testing.T) {
	w, system := openBrowser(t)
	address, _ := server(t, "zorp", "127.0.0.1:0")
	w.visit(address)
	system.shows("zorp / 1")
	area := func() (size float64) {
		w.layout()
		for _, region := range w.ui.SystemWebViews()[0].VisibleRegions {
			size += region.W * region.H
		}
		return size
	}
	fills := func(what string) {
		t.Helper()
		size, page := area(), w.ui.SystemWebViews()[0].Bounds
		if tab, _ := w.ui.Bounds("browser"); page.W != tab.W || page.H < tab.H-60 || size != page.W*page.H {
			t.Errorf("%s: the page has %+v of the tab's %+v, and shows %v", what, page, tab, size)
		}
	}
	fills("at first")
	w.ask("Zorp?", "Quux", choice{label: "Yes"})
	if got := area(); got != 0 {
		t.Errorf("a question leaves %v of the page", got)
	}
	w.closeQuestion()
	fills("after the question")

	before := w.ui.SystemWebViews()[0].Bounds
	line, _ := w.ui.Bounds("split::handle:0")
	x, y := line.X+line.W/2, line.Y+40
	w.ui.PointerDown(x, y)
	w.ui.PointerMove(x-60, y)
	fills("during a drag of the edge")
	w.ui.PointerUp(x-60, y)
	fills("after a drag of the edge")
	if now := w.ui.SystemWebViews()[0].Bounds; now.W < before.W+50 {
		t.Errorf("a wider panel changed the page from %+v to %+v", before, now)
	}
	w.resize(minWindow)
	w.click("panel-toggle")
	w.layout()
	fills("instead of the chat")

	w.ui.OnActionError = nil
	whole := area()
	w.ui.ReportError("Zorp", errors.New("quux"))
	w.wait("room for the message", func() bool { return area() < whole })
}

func TestNamesInTheBrowser(t *testing.T) {
	w, system := openBrowser(t)
	address, _ := server(t, "zorp", "127.0.0.1:0")
	w.visit(address)
	system.shows("zorp / 1")
	names := map[string]string{}
	for _, node := range w.ui.AccessibilityTree() {
		names[node.WidgetID] = node.Name
	}
	for id, want := range map[string]string{
		"browser-back": "Previous address", "browser-next": "Next address", "browser-load": "Load the address again",
		"browser-address": "Address of a web page", "browser-outside": "Open in your browser", w.browser().view.id: "Web page",
	} {
		if names[id] != want {
			t.Errorf("%s is called %q, want %q", id, names[id], want)
		}
	}
}
