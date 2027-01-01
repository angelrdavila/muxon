package ui

import (
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
)

// loggingTab writes down what the panel tells it.
type loggingTab struct {
	name  string
	calls []string
}

func (l *loggingTab) label() (string, lucide.Icon) { return l.name, lucide.Info }
func (l *loggingTab) element() fluidui.Element {
	return fluidui.Button("Inside " + l.name).ID(l.name + "-inside")
}
func (l *loggingTab) shown()  { l.calls = append(l.calls, "shown") }
func (l *loggingTab) hidden() { l.calls = append(l.calls, "hidden") }
func (l *loggingTab) close()  { l.calls = append(l.calls, "close") }
func (l *loggingTab) follow(c *chatView) {
	call := "none"
	if c != nil {
		call = "follow " + c.session.Workspace()
	}
	l.calls = append(l.calls, call)
}

// take returns the calls since the last time.
func (l *loggingTab) take() string {
	calls := strings.Join(l.calls, ", ")
	l.calls = nil
	return calls
}

// openPanel returns a window with two tabs that write down their calls.
func openPanel(t *testing.T) (*testWindow, *loggingTab, *loggingTab) {
	t.Helper()
	first, second := &loggingTab{name: "Zorp"}, &loggingTab{name: "Quux"}
	window := NewWindow(Options{})
	window.panel = newPanel(window, []panelTab{first, second})
	return openWindow(t, window), first, second
}

func (w *testWindow) pressKey(key fluidui.Key, mods fluidui.Modifiers) {
	w.t.Helper()
	if err := w.ui.KeyDownWithModifiers(key, mods); err != nil {
		w.t.Fatal(err)
	}
	w.layout()
	w.layout()
}

// togglePanel clicks the icon of the tab that the panel is at, which opens or closes the panel.
func (w *testWindow) togglePanel() {
	w.t.Helper()
	w.click(iconOf(w.panel.at))
}

// pressed returns the names of the tabs whose icons are pressed.
func (w *testWindow) pressed() string {
	w.t.Helper()
	w.layout()
	var names []string
	for _, tab := range w.panel.tabs {
		if w.widget(iconOf(tab)).Checked {
			name, _ := tab.label()
			names = append(names, name)
		}
	}
	return strings.Join(names, ", ")
}

// width is that of a widget on the screen, or 0 if it is hidden.
func (w *testWindow) width(id string) float64 {
	w.t.Helper()
	if w.widget(id).Hidden {
		return 0
	}
	bounds, _ := w.ui.Bounds(id)
	return bounds.W
}

// expect checks the widths of the chat and the panel.
func (w *testWindow) expect(what string, chat, side float64) {
	w.t.Helper()
	if gotChat, gotSide := w.width("main"), w.width("panel"); math.Abs(gotChat-chat) > 1 || math.Abs(gotSide-side) > 1 {
		w.t.Errorf("%s: the chat is %.1f wide and the panel %.1f, want %.1f and %.1f", what, gotChat, gotSide, chat, side)
	}
}

func TestOpenAndCloseThePanel(t *testing.T) {
	w, _, _ := openPanel(t)
	w.show(newSession(t, nil))
	w.layout()
	const space = 1280 - sidebarWidth
	w.expect("at first", space, 0)
	w.togglePanel()
	w.layout()
	w.expect("after a click", space-divider-panelWish, panelWish)
	if got := w.pressed(); got != "Zorp" {
		t.Errorf("the panel is open, and the pressed icon is %q", got)
	}
	for _, mods := range []fluidui.Modifiers{{Control: true}, {Meta: true}} {
		w.pressKey(fluidui.KeyJ, mods)
		w.expect("closed by key", space, 0)
		w.pressKey(fluidui.KeyJ, mods)
		w.expect("opened by key", space-divider-panelWish, panelWish)
	}
	w.pressKey(fluidui.KeyJ, fluidui.Modifiers{Control: true, Shift: true})
	w.expect("after another key", space-divider-panelWish, panelWish)

	if err := w.ui.Focus("Zorp-inside"); err != nil {
		t.Fatal(err)
	}
	w.pressKey(fluidui.KeyJ, fluidui.Modifiers{Control: true})
	if focus := w.ui.Focused(); focus != "prompt::input" {
		t.Errorf("after closing the panel with the focus in it, the focus is on %q", focus)
	}
	w.settings.show()
	w.layout()
	w.pressKey(fluidui.KeyJ, fluidui.Modifiers{Control: true})
	if w.panel.open {
		t.Error("the key works while the settings cover the panel")
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestIconsOfTheTabs(t *testing.T) {
	w, first, second := openPanel(t)
	w.show(newSession(t, nil))
	w.layout()
	first.take()
	second.take()
	const space = 1280 - sidebarWidth
	for _, step := range []struct {
		press, pressed, first, second string
		open                          bool
	}{
		{"Quux", "Quux", "", "shown", true},
		{"Zorp", "Zorp", "shown", "hidden", true},
		{"Zorp", "", "hidden", "", false},
		{"Quux", "Quux", "", "shown", true},
		{"Quux", "", "", "hidden", false},
	} {
		w.click("panel-icon:" + step.press)
		w.layout()
		w.layout()
		what := "after a click on " + step.press
		if step.open {
			w.expect(what, space-divider-panelWish, panelWish)
		} else {
			w.expect(what, space, 0)
		}
		if got := w.pressed(); got != step.pressed {
			t.Errorf("%s: the pressed icon is %q, want %q", what, got, step.pressed)
		}
		if one, two := first.take(), second.take(); one != step.first || two != step.second {
			t.Errorf("%s: the tabs were told %q and %q, want %q and %q", what, one, two, step.first, step.second)
		}
		if last, err := recent.LastPanel(); err != nil || last.Open != step.open {
			t.Errorf("%s: remembered %+v, %v", what, last, err)
		}
	}

	w.pressKey(fluidui.KeyJ, fluidui.Modifiers{Control: true})
	if got := w.pressed(); got != "Quux" {
		t.Errorf("the key opened the panel at %q, not at the last tab", got)
	}
	w.resize(minWindow)
	const narrow = minWindow - sidebarWidth
	if w.expect("narrow", narrow, 0); w.pressed() != "" {
		t.Errorf("no tab is on the screen, but the icon %q is pressed", w.pressed())
	}
	w.click("panel-icon:Quux")
	w.layout()
	w.expect("instead of the chat", 0, narrow)
	w.click("panel-icon:Zorp")
	w.layout()
	if w.expect("another tab instead of the chat", 0, narrow); w.pressed() != "Zorp" {
		t.Errorf("the pressed icon is %q", w.pressed())
	}
	w.click("panel-icon:Zorp")
	w.layout()
	w.expect("back to the chat", narrow, 0)
	w.noProblems()
}

func TestTheFocusFollowsTheTab(t *testing.T) {
	w, _, second := openPanel(t)
	w.show(newSession(t, nil))
	w.togglePanel()
	w.layout()
	for from, want := range map[string]string{"Zorp-inside": "panel-icon:Quux", "prompt::input": "prompt::input"} {
		w.turnToTab("Zorp")
		if err := w.ui.Focus(from); err != nil {
			t.Fatal(err)
		}
		w.panel.bring(second, false)
		w.layout()
		if focus := w.ui.Focused(); w.turnedTo() != "Quux" || focus != want {
			t.Errorf("the focus went from %s to %q, want %s", from, focus, want)
		}
	}
	w.noProblems()
}

func TestTheIconsCoverNothing(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.chat.status.waiting.Set(true)
	w.chat.status.running.Set("12 running")
	w.chat.status.some.Set(true)
	// Without fonts a text has no size, so each gets about what it has on a screen.
	status := map[string]float64{"chat-id": 176, "chat-id-copy": 36, "status-waiting": 150, "status-running": 120}
	for id, width := range status {
		w.widget(id).Flex.Width, w.widget(id).Flex.Height = fluidui.Px(width), fluidui.Px(32)
	}
	for _, width := range []float64{1280, minWindow} {
		w.resize(width)
		header, _ := w.ui.Bounds("header")
		icons, _ := w.ui.Bounds("panel-icons")
		if icons.X+icons.W > width {
			t.Errorf("in a window of %.0f the icons end at %.0f", width, icons.X+icons.W)
		}
		for id, want := range status {
			bounds, _ := w.ui.Bounds(id)
			if bounds.W != want || bounds.X+bounds.W > icons.X || bounds.Y+bounds.H > header.Y+header.H {
				t.Errorf("in a window of %.0f, %s is at %+v, the icons at %+v and the header at %+v", width, id, bounds, icons, header)
			}
		}
	}
}

func TestPanelNames(t *testing.T) {
	w, _, _ := openPanel(t)
	w.togglePanel()
	w.layout()
	w.layout()
	names := map[string]string{}
	for _, node := range w.ui.AccessibilityTree() {
		names[node.WidgetID] = node.Name
	}
	for id, want := range map[string]string{
		"panel": "Panel beside the chat", "panel-icons": "Tabs of the panel", "panel-icon:Zorp": "Zorp", "panel-icon:Quux": "Quux",
		"panel-tabs::panel:Zorp": "Zorp",
	} {
		if names[id] != want {
			t.Errorf("%s is called %q, want %q", id, names[id], want)
		}
	}
	for id, want := range map[string]string{"panel-icon:Zorp": "Zorp (Ctrl or Cmd+J)", "panel-icon:Quux": "Quux"} {
		if got := w.widget(id).Tooltip; got != want {
			t.Errorf("%s has the tooltip %q, want %q", id, got, want)
		}
	}
	if names["split::handle:0"] == "" {
		t.Error("the line between the chat and the panel has no name")
	}
}

func TestPanelKeepsItsWidth(t *testing.T) {
	w, _, _ := openPanel(t)
	w.togglePanel()
	w.layout()
	line, _ := w.ui.Bounds("split::handle:0")
	x, y := line.X+line.W/2, line.Y+40
	w.ui.PointerDown(x, y)
	w.ui.PointerMove(x-60, y)
	w.layout()
	w.expect("during a drag", 1040-divider-panelWish-60, panelWish+60)
	w.ui.PointerMove(x-100, y)
	w.ui.PointerUp(x-100, y)
	w.layout()
	const side = panelWish + 100
	w.expect("after a drag", 1040-divider-side, side)

	w.resize(1600)
	w.expect("in a wider window", 1360-divider-side, side)
	w.resize(1100)
	w.expect("in a smaller window", minChat, 860-divider-minChat)
	w.resize(1280)
	w.expect("in the first window", 1040-divider-side, side)
	w.togglePanel()
	w.togglePanel()
	w.layout()
	w.expect("opened again", 1040-divider-side, side)

	again, _, _ := openPanel(t)
	again.layout()
	again.expect("after a restart", 1040-divider-side, side)
	again.togglePanel()
	last, err := recent.LastPanel()
	if err != nil || last.Open || math.Abs(last.Width-side) > 1 {
		t.Errorf("remembered %+v, %v", last, err)
	}
	third, _, _ := openPanel(t)
	third.layout()
	third.expect("closed before the restart", 1040, 0)
}

func TestPanelInANarrowWindow(t *testing.T) {
	w, tab, _ := openPanel(t)
	w.show(newSession(t, nil))
	w.togglePanel()
	w.layout()
	if err := w.ui.Focus("Zorp-inside"); err != nil {
		t.Fatal(err)
	}
	tab.take()

	w.resize(minWindow)
	const space = minWindow - sidebarWidth
	w.expect("narrow", space, 0)
	if focus := w.ui.Focused(); focus != "prompt::input" || tab.take() != "hidden" || w.pressed() != "" {
		t.Errorf("the panel is gone, but the focus is on %q", focus)
	}
	w.pressKey(fluidui.KeyJ, fluidui.Modifiers{Control: true})
	w.expect("instead of the chat", 0, space)
	if focus := w.ui.Focused(); focus != "panel-icon:Zorp" || tab.take() != "shown" {
		t.Errorf("the panel is there, but the focus is on %q", focus)
	}
	w.show(newSession(t, nil))
	w.layout()
	w.layout()
	w.expect("another session", space, 0)
	for what, leave := range map[string]func(){
		"the open project":   func() { w.openProject(w.chat.session.Workspace()) },
		"after the settings": func() { w.settings.show(); w.layout(); w.click("settings-close") },
	} {
		w.togglePanel()
		w.layout()
		w.expect("instead of the chat again", 0, space)
		leave()
		w.layout()
		w.layout()
		w.expect(what, space, 0)
		if focus := w.ui.Focused(); focus != "prompt::input" {
			t.Errorf("%s: the focus is on %q", what, focus)
		}
	}
	w.togglePanel()
	w.layout()

	w.resize(1280)
	w.expect("wide again", 1040-divider-panelWish, panelWish)
	w.resize(minWindow)
	w.expect("narrow again", space, 0)
	w.resize(1280)
	w.expect("the user never closed it", 1040-divider-panelWish, panelWish)
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestSessionBeforeTheFirstFrame(t *testing.T) {
	w := &testWindow{Window: NewWindow(Options{}), t: t, clipboard: &memoryClipboard{}, screen: screen}
	ui := fluidui.NewUI()
	ui.OnActionError = w.failed
	if err := ui.AddTree(w.content()); err != nil {
		t.Fatal(err)
	}
	w.attach(ui)
	t.Cleanup(w.close)
	w.show(newSession(t, nil))
	w.layout()
	w.layout()
	if focus := w.ui.Focused(); focus != "prompt::input" || len(w.problems()) > 0 {
		t.Errorf("the focus is on %q, errors: %v", focus, w.problems())
	}
}

func TestDividePanel(t *testing.T) {
	const both = minChat + divider + minPanel
	for _, tt := range []struct {
		space, width   float64
		open, covering bool
		chat, side     float64
	}{
		{1000, 440, false, false, 1000, 0},
		{1000, 440, true, true, 559, 440},
		{1000, 10, true, false, 599, minPanel},
		{1000, 5000, true, false, minChat, 599},
		{both, 440, true, false, minChat, minPanel},
		{both - 1, 440, true, false, both - 1, 0},
		{both - 1, 440, true, true, 0, both - 1},
	} {
		p := &panel{open: tt.open, width: tt.width, covering: tt.covering}
		if chat, side := p.divide(tt.space); chat != tt.chat || side != tt.side {
			t.Errorf("%+v was divided into %v and %v", tt, chat, side)
		}
	}
}

func TestPanelTellsItsTabs(t *testing.T) {
	w, first, second := openPanel(t)
	expect := func(what, wantFirst, wantSecond string) {
		t.Helper()
		w.layout()
		w.layout()
		if gotFirst, gotSecond := first.take(), second.take(); gotFirst != wantFirst || gotSecond != wantSecond {
			t.Errorf("%s: the tabs were told %q and %q, want %q and %q", what, gotFirst, gotSecond, wantFirst, wantSecond)
		}
	}
	expect("start", "", "")
	w.togglePanel()
	expect("open the panel", "shown", "")
	if err := w.ui.SetTabsValue("panel-tabs", "Quux"); err != nil {
		t.Fatal(err)
	}
	expect("another tab", "hidden", "shown")
	one, two := newSession(t, nil), newSession(t, nil)
	w.show(one)
	expect("a session", "follow "+one.Workspace(), "follow "+one.Workspace())
	w.show(two)
	expect("another session", "follow "+two.Workspace(), "follow "+two.Workspace())
	if _, ok := w.ui.Lookup("Quux-inside"); !ok {
		t.Error("the tab did not stay when the session changed")
	}
	w.settings.show()
	expect("open the settings", "", "hidden")
	w.click("settings-close")
	expect("close the settings", "", "shown")
	w.togglePanel()
	expect("close the panel", "", "hidden")
	w.panel.close()
	expect("close the window", "close", "close")
}

func TestTabNamesDiffer(t *testing.T) {
	var names []string
	for _, tab := range NewWindow(Options{}).panel.tabs {
		name, icon := tab.label()
		if name == "" || icon == 0 || slices.Contains(names, name) {
			t.Errorf("a tab is called %q, with the icon %v", name, icon)
		}
		names = append(names, name)
	}
}
