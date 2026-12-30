package ui

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/platform"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

// terminalWindow is a window that shows the terminals of its first session.
type terminalWindow struct {
	*testWindow
	tab *terminalTab
	// program and role are what the next shell is, or "" for a shell of the system.
	program, role string

	mu     sync.Mutex
	shells []platform.ShellOptions
}

// started are the shells so far.
func (w *terminalWindow) started() []platform.ShellOptions {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.shells)
}

func openTerminals(t *testing.T, sessions ...*app.Session) *terminalWindow {
	t.Helper()
	window, home := NewWindow(Options{Version: "test"}), t.TempDir()
	at := slices.IndexFunc(window.panel.tabs, func(tab panelTab) bool { _, ok := tab.(*terminalTab); return ok })
	w := &terminalWindow{tab: window.panel.tabs[at].(*terminalTab)}
	w.tab.start = func(opt platform.ShellOptions) (*platform.Shell, error) {
		w.mu.Lock()
		w.shells = append(w.shells, opt)
		w.mu.Unlock()
		opt.Program = "/bin/sh"
		if runtime.GOOS == "windows" {
			opt.Program = "powershell.exe"
		}
		if w.program != "" {
			opt.Program = w.program
			opt.Env = append(opt.Env, "MUXON_TEST_PROGRAM="+w.role)
		}
		opt.Env = append(opt.Env, "HOME="+home, "ZDOTDIR="+home, "HISTFILE=", "ENV=")
		return platform.StartShell(opt)
	}
	w.testWindow = openWindow(t, window)
	if len(sessions) > 0 {
		w.show(sessions[0])
	}
	w.click("panel-toggle")
	w.layout()
	return w
}

// play makes the next shell the program in testdata, in one of its roles.
func (w *terminalWindow) play(role string) {
	w.t.Helper()
	if w.program == "" {
		w.program = filepath.Join(w.t.TempDir(), "program.exe")
		if out, err := exec.Command("go", "build", "-o", w.program, "./testdata/program").CombinedOutput(); err != nil {
			w.t.Fatalf("build the program: %v\n%s", err, out)
		}
	}
	w.role = role
}

func (w *terminalWindow) turnTo(tab string) {
	w.t.Helper()
	if err := w.ui.SetTabsValue("panel-tabs", tab); err != nil {
		w.t.Fatal(err)
	}
	w.layout()
	w.layout()
}

// at is the terminal on the screen, when its shell was asked for.
func (w *terminalWindow) at() *terminalView {
	w.t.Helper()
	w.wait("terminal", func() bool { return w.tab.open != nil && w.tab.open.at != nil && w.tab.open.at.run != nil })
	return w.tab.open.at
}

// typeLine types text and presses Enter in the terminal on the screen.
func (w *terminalWindow) typeLine(text string) {
	w.t.Helper()
	if !w.ui.FocusWidget(w.at().id) {
		w.t.Fatal("the terminal does not take the focus")
	}
	w.ui.TextInput(text)
	w.pressKey(fluidui.KeyEnter, fluidui.Modifiers{})
}

// expectScreen waits until the terminal on the screen shows text.
func (w *terminalWindow) expectScreen(text string) {
	w.t.Helper()
	t := w.at()
	w.waitFor(func() string { return t.text() }, text)
}

func (w *terminalWindow) waitFor(shown func() string, text string) {
	w.t.Helper()
	for end := time.Now().Add(30 * time.Second); !strings.Contains(shown(), text); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			w.t.Fatalf("no %q on the screen:\n%s\nerrors: %v", text, shown(), w.problems())
		}
		w.layout()
	}
}

// text is all text of the terminal, also what was scrolled away.
func (t *terminalView) text() string {
	ui, root := t.tab.w.ui, t.screen.Root()
	focus := ui.Focused()
	t.mute(func() {
		root.OnPointer(fluidui.PointerEvent{Phase: fluidui.PointerPress, Y: -root.ScrollY})
		root.OnPointer(fluidui.PointerEvent{Phase: fluidui.PointerCancel, X: 1e6, Y: 1e6})
	})
	text := t.selection()
	t.unselect()
	ui.RestoreFocus(focus)
	return text
}

func (w *terminalWindow) expectNoProblems() {
	w.t.Helper()
	if problems := w.problems(); len(problems) > 0 {
		w.t.Errorf("errors: %v", problems)
	}
}

func TestTerminal(t *testing.T) {
	session := newSession(t, nil)
	w := openTerminals(t, session)
	for range 5 {
		w.layout()
	}
	if len(w.started()) > 0 {
		t.Fatal("a shell started before the tab was shown")
	}
	w.turnTo("Terminal")
	if focus := w.ui.Focused(); strings.HasPrefix(focus, "terminal-1") {
		t.Error("turning to the tab takes the focus into the terminal")
	}
	w.typeLine("echo zorp-$((40+2))")
	w.expectScreen("zorp-42")
	if opt := w.started()[0]; opt.Dir != session.Workspace() || opt.Columns < 40 || opt.Rows < 20 || !slices.Contains(opt.Env, "TERM=xterm-256color") {
		t.Errorf("started with %+v", opt)
	}
	w.expectNoProblems()
}

func TestNewTerminalAfterTheEnd(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	w.turnTo("Terminal")
	w.typeLine("echo zorp-$((40+2))")
	w.expectScreen("zorp-42")
	first := w.at()
	w.typeLine("exit 3")
	w.wait("end", first.over.Get)
	if text := w.text(); !strings.Contains(text, " ended with exit code 3.") || !strings.Contains(text, "Terminal 1 (ended)") {
		t.Errorf("after the end the window shows:\n%s", text)
	}
	screen, _ := w.ui.Bounds(first.id)
	notice, _ := w.ui.Bounds(first.id + "-notice")
	again, _ := w.ui.Bounds(first.id + "-again")
	if notice.Y < screen.Y+screen.H || notice.W < 100 || notice.X+notice.W > again.X || screen.W < minPanel-50 {
		t.Errorf("the terminal is at %v, how it ended at %v and the button at %v", screen, notice, again)
	}
	w.click(first.id + "-again")
	w.typeLine("echo quux-$((3+4))")
	w.expectScreen("quux-7")
	if strings.Contains(w.text(), "ended with") || strings.Contains(first.text(), "zorp-42") || len(w.started()) != 2 {
		t.Errorf("after a new start the window shows:\n%s\nand the terminal\n%s", w.text(), first.text())
	}
	w.expectNoProblems()
}

func TestSeveralTerminals(t *testing.T) {
	one, again, two := newSession(t, nil), newSession(t, nil), newSession(t, nil)
	again.Close()
	again = app.NewSession(app.SessionOptions{Workspace: one.Workspace(), Version: "test", Trusted: true})
	w := openTerminals(t, one)
	w.turnTo("Terminal")
	w.typeLine("mark=first")
	w.click("terminal-add")
	w.layout()
	if focus := w.ui.Focused(); focus != "terminal-2" {
		t.Errorf("a new terminal does not have the focus, but %q", focus)
	}
	w.typeLine("mark=second")
	w.click("terminal-1-button")
	w.layout()
	if focus := w.ui.Focused(); focus != "terminal-1" {
		t.Errorf("the terminal that was picked does not have the focus, but %q", focus)
	}
	check := func(what, mark string) {
		t.Helper()
		w.typeLine("echo " + what + "-$mark")
		w.expectScreen(what + "-" + mark)
	}
	if runtime.GOOS == "windows" {
		check = func(string, string) {}
	}
	check("one", "first")
	w.click("terminal-2-button")
	check("two", "second")

	w.turnTo("Changes")
	w.turnTo("Terminal")
	check("tab", "second")
	w.click("panel-toggle")
	w.layout()
	w.click("panel-toggle")
	w.layout()
	check("panel", "second")
	w.show(again)
	w.layout()
	check("session", "second")

	w.show(two)
	w.layout()
	text := w.text()
	if !strings.Contains(text, "Terminals of other projects still run: "+filepath.Base(one.Workspace())) || strings.Contains(text, "Terminal 2") {
		t.Errorf("in another project the window shows:\n%s", text)
	}
	w.typeLine("echo zorp-$((40+2))")
	w.expectScreen("zorp-42")
	if at := w.at(); at.number != 1 || w.started()[2].Dir != two.Workspace() {
		t.Errorf("the terminal of the other project is number %d in %s", at.number, w.started()[2].Dir)
	}
	w.show(again)
	w.layout()
	check("back", "second")

	second := w.at()
	w.click("terminal-close")
	w.layout()
	if at := w.at(); at.number != 1 || w.ui.Focused() != at.id {
		t.Errorf("after closing one, terminal %d is there, and the focus is on %q", at.number, w.ui.Focused())
	}
	check("left", "first")
	run := second.run.(*shellRun)
	run.mu.Lock()
	shell := run.shell
	run.mu.Unlock()
	if code := shell.Wait(); code == 0 {
		t.Errorf("the closed shell ended with %d", code)
	}
	w.click("terminal-close")
	w.layout()
	if text := w.text(); !strings.Contains(text, "No terminal is open in this project.") || w.ui.Focused() != "terminal-add" {
		t.Errorf("without a terminal the focus is on %q and the window shows:\n%s", w.ui.Focused(), text)
	}
	w.turnTo("Changes")
	w.turnTo("Terminal")
	w.typeLine("echo zorp-$((50+2))")
	w.expectScreen("zorp-52")
	w.expectNoProblems()
}

func TestTerminalWaitsForTrust(t *testing.T) {
	folder := testutil.CopyFixture(t, "go-failing-test")
	w := openTerminals(t, app.NewSession(app.SessionOptions{Workspace: folder, Version: "test"}))
	w.turnTo("Terminal")
	if text := w.text(); len(w.started()) > 0 || !strings.Contains(text, "only in a folder that you trust") {
		t.Fatalf("%d shells started, and the window shows:\n%s", len(w.started()), text)
	}
	for _, button := range []string{"terminal-add", "terminal-trust"} {
		w.click(button)
		w.layout()
		if w.asking == 0 {
			t.Errorf("%s does not ask for trust", button)
		}
		w.click("ask-0")
		w.layout()
	}
	if len(w.started()) > 0 {
		t.Fatal("a shell started without trust")
	}
	w.click("terminal-trust")
	w.layout()
	w.click("ask-1")
	w.typeLine("echo zorp-$((40+2))")
	w.expectScreen("zorp-42")
	if len(w.started()) != 1 || strings.Contains(w.text(), "Trust this folder") {
		t.Errorf("%d shells started, and the window shows:\n%s", len(w.started()), w.text())
	}
	w.typeLine("exit")
	w.wait("end", w.at().over.Get)
	w.show(app.NewSession(app.SessionOptions{Workspace: folder, Version: "test"}))
	for answer, started := range []int{1, 2} {
		w.click(w.tab.open.at.id + "-again")
		w.layout()
		if w.asking == 0 {
			t.Fatal("another session of the folder does not ask for trust")
		}
		w.click(fmt.Sprintf("ask-%d", answer))
		w.wait("answer", func() bool { return w.asking == 0 && len(w.started()) >= started })
		if len(w.started()) != started {
			t.Fatalf("after answer %d there were %d shells, want %d", answer, len(w.started()), started)
		}
	}
	w.expectNoProblems()
}

func TestTerminalWithoutAShell(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	start := w.tab.start
	w.tab.start = func(platform.ShellOptions) (*platform.Shell, error) { return nil, errors.New("zorp is broken") }
	w.turnTo("Terminal")
	terminal := w.at()
	w.wait("error", terminal.over.Get)
	if text := w.text(); !strings.Contains(text, "There is no shell: zorp is broken") {
		t.Errorf("the window shows:\n%s", text)
	}
	w.tab.start = start
	w.click(terminal.id + "-again")
	w.typeLine("echo zorp-$((40+2))")
	w.expectScreen("zorp-42")
}

func TestTerminalSize(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	w.turnTo("Terminal")
	command := "stty size"
	if runtime.GOOS == "windows" {
		command = `"$([Console]::WindowHeight) $([Console]::WindowWidth)"`
	}
	check := func(what string) {
		t.Helper()
		terminal := w.at()
		w.wait("size "+what, func() bool {
			columns, rows := terminal.space()
			return terminal.columns == columns && terminal.rows == rows && w.settledTerminal(terminal)
		})
		w.typeLine(command)
		w.expectScreen(fmt.Sprintf("\n%d %d\n", terminal.rows, terminal.columns))
		root := terminal.screen.Root()
		if room := root.Bounds.W - 2*terminalPadding - float64(terminal.columns)*fluidui.TerminalCellWidth(terminalFont); room < 0 || room > 10 {
			t.Errorf("%s: %.1f pixels are left beside the text", what, room)
		}
		if w.typeLine("clear"); root.ContentWidth > root.Bounds.W {
			t.Errorf("%s: the text is %.1f wide on a screen of %.1f", what, root.ContentWidth, root.Bounds.W)
		}
	}
	check("at first")
	before := w.at().columns
	line, _ := w.ui.Bounds("split::handle:0")
	x, y := line.X+line.W/2, line.Y+40
	w.ui.PointerDown(x, y)
	for move := 10.0; move <= 100; move += 10 {
		w.ui.PointerMove(x-move, y)
		w.layout()
	}
	w.ui.PointerUp(x-100, y)
	w.layout()
	w.wait("wider terminal", func() bool { return w.at().columns > before+10 })
	check("in a wider panel")
	w.screen.H = 600
	w.resize(1100)
	check("in a smaller window")
	w.turnTo("Changes")
	w.screen.H = 700
	w.resize(1300)
	w.turnTo("Terminal")
	check("after a change while it was hidden")
	if _, err := w.at().screen.Write([]byte("\x1b[?3h")); err != nil {
		t.Fatal(err)
	}
	check("after a program asked for 132 columns")
	w.expectNoProblems()
}

// settledTerminal reports whether no change of the size waits any longer.
func (w *terminalWindow) settledTerminal(t *terminalView) bool {
	time.Sleep(settled + 20*time.Millisecond)
	w.layout()
	columns, rows := t.space()
	return t.columns == columns && t.rows == rows
}

func TestTerminalKeys(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	w.turnTo("Terminal")
	terminal := w.at()
	if !w.ui.FocusWidget(terminal.id) {
		t.Fatal("no focus")
	}
	control, alt, shift, meta := fluidui.Modifiers{Control: true}, fluidui.Modifiers{Alt: true}, fluidui.Modifiers{Shift: true}, fluidui.Modifiers{Meta: true}
	word := func(typed, sent string) string {
		if platform.AltTypes {
			return typed
		}
		return sent
	}
	for _, tt := range []struct {
		name string
		key  fluidui.Key
		mods fluidui.Modifiers
		text string
		want string
	}{
		{"letter", fluidui.KeyA, fluidui.Modifiers{}, "a", "a"},
		{"letter of another language", "", fluidui.Modifiers{}, "ß", "ß"},
		{"character with Alt", "", alt, "[", word("[", "\x1b[")},
		{"space", fluidui.KeySpace, fluidui.Modifiers{}, " ", " "},
		{"space with Shift", fluidui.KeySpace, shift, " ", " "},
		{"interrupt", fluidui.KeyC, control, "", "\x03"},
		{"end of input", fluidui.KeyD, control, "", "\x04"},
		{"escape", fluidui.KeyEscape, fluidui.Modifiers{}, "", "\x1b"},
		{"completion", fluidui.KeyTab, fluidui.Modifiers{}, "", "\t"},
		{"back", fluidui.KeyTab, shift, "", "\x1b[Z"},
		{"up", fluidui.KeyUp, fluidui.Modifiers{}, "", "\x1b[A"},
		{"word to the left", fluidui.KeyLeft, alt, "", word("\x1bb", "\x1b[1;3D")},
		{"word to the right", fluidui.KeyRight, alt, "", word("\x1bf", "\x1b[1;3C")},
		{"delete a word", fluidui.KeyBackspace, alt, "", "\x1b\x7f"},
		{"for the window", fluidui.KeyS, meta, "", ""},
	} {
		sent := terminal.mute(func() {
			if tt.key != "" {
				w.pressKey(tt.key, tt.mods)
			}
			if tt.text != "" {
				w.ui.TextInputWithModifiers(tt.text, tt.mods)
			}
		})
		if sent != tt.want {
			t.Errorf("%s: sent %q, want %q", tt.name, sent, tt.want)
		}
		if focus := w.ui.Focused(); focus != terminal.id {
			t.Fatalf("%s: the focus went to %q", tt.name, focus)
		}
	}
	w.pressKey(fluidui.KeyJ, control)
	if w.width("panel") != 0 {
		t.Error("the key for the panel does not work in the terminal")
	}
	w.pressKey(fluidui.KeyJ, control)
	for _, mods := range []fluidui.Modifiers{{Control: true}, {Control: true, Shift: true}} {
		if !w.ui.FocusWidget(terminal.id) {
			t.Fatal("no focus")
		}
		w.pressKey(fluidui.KeyTab, mods)
		if focus := w.ui.Focused(); focus == terminal.id || focus == "" {
			t.Errorf("Tab with %+v leaves the focus on %q", mods, focus)
		}
	}
	w.expectNoProblems()
}

func TestRepliesOfTheTerminal(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	w.turnTo("Terminal")
	terminal := w.at()
	for question, want := range map[string]string{
		"\x1b[>4;2m\x1b[?4m":      "\x1b[>4;2m",
		"\x1b[?12$p":              "\x1b[?12;2$y",
		"\x1b[H\x1b[6n":           "\x1b[1;1R",
		"\x1b[4 q\x1bP$q q\x1b\\": "\x1bP1$r4 q\x1b\\",
	} {
		got := terminal.mute(func() {
			if _, err := terminal.screen.Write([]byte(question)); err != nil {
				t.Fatal(err)
			}
		})
		if got != want {
			t.Errorf("%q is answered with %q, want %q", question, got, want)
		}
	}
}

func TestCopyFromTheTerminal(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	w.play("pieces")
	w.turnTo("Terminal")
	w.expectScreen("still shown")
	terminal := w.at()
	if !w.ui.FocusWidget(terminal.id) {
		t.Fatal("no focus")
	}
	if terminal.copy() {
		t.Error("copied without a selection")
	}
	bounds, _ := w.ui.Bounds(terminal.id)
	cell := fluidui.TerminalCellWidth(terminalFont)
	drag := func() {
		y := bounds.Y + terminalPadding + 5
		w.ui.PointerDown(bounds.X+terminalPadding+3*cell+1, y)
		w.ui.PointerMove(bounds.X+terminalPadding+20*cell, y)
		w.ui.PointerUp(bounds.X+terminalPadding+40*cell, y)
		w.layout()
	}
	keys := map[fluidui.Key]fluidui.Modifiers{fluidui.KeyC: {Meta: true}, fluidui.KeyInsert: {Control: true}}
	if platform.ControlCopies {
		keys[fluidui.KeyC] = fluidui.Modifiers{Control: true}
	}
	for key, mods := range keys {
		w.clipboard.text = ""
		drag()
		if commands := terminal.screen.Root().EditCommands(); commands != fluidui.EditCopy|fluidui.EditPaste {
			t.Errorf("the menu of the app offers %v with a selection", commands)
		}
		if sent := terminal.mute(func() { w.pressKey(key, mods) }); w.clipboard.text != "still shown" || sent != "" {
			t.Errorf("%s copied %q and sent %q", key, w.clipboard.text, sent)
		}
	}
	w.clipboard.text = ""
	drag()
	if err := w.ui.OpenContextMenu(terminal.id+"-menu", bounds.X+50, bounds.Y+50); err != nil {
		t.Fatal(err)
	}
	w.layout()
	w.pressKey(fluidui.KeyEnter, fluidui.Modifiers{})
	if w.clipboard.text != "still shown" || w.ui.Focused() != terminal.id {
		t.Errorf("the menu copied %q, and the focus is on %q", w.clipboard.text, w.ui.Focused())
	}
	terminal.unselect()
	if text := terminal.selection(); text != "" {
		t.Errorf("%q is still selected", text)
	}
	if sent := terminal.mute(func() { w.pressKey(fluidui.KeyC, fluidui.Modifiers{Control: true}) }); sent != "\x03" {
		t.Errorf("without a selection Ctrl+C sends %q", sent)
	}
	w.expectNoProblems()
}

func TestPasteIntoTheTerminal(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	w.play("pieces")
	w.turnTo("Terminal")
	w.expectScreen("still shown")
	terminal := w.at()
	const noFocusReports = "\x1b[?1004l"
	if _, err := terminal.screen.Write([]byte(noFocusReports)); err != nil {
		t.Fatal(err)
	}
	paste := func(text string) string {
		t.Helper()
		if !w.ui.FocusWidget(terminal.id) {
			t.Fatal("no focus")
		}
		w.clipboard.text = text
		return terminal.mute(func() { w.pressKey(fluidui.KeyV, fluidui.Modifiers{Control: true, Shift: true}) })
	}
	if sent := paste("ls\x1b[201~\x07 -l\t"); sent != "ls[201~ -l\t" || w.asking != 0 {
		t.Errorf("pasting a line sent %q", sent)
	}
	const lines = "echo one\r\necho two\necho three"
	if sent := paste(lines); sent != "" || w.asking == 0 || !strings.Contains(w.text(), "echo two") {
		t.Fatalf("pasting lines sent %q, and the window shows:\n%s", sent, w.text())
	}
	w.click("ask-0")
	w.layout()
	if focus := w.ui.Focused(); focus != terminal.id {
		t.Errorf("after the question the focus is on %q", focus)
	}
	paste(lines)
	sent := terminal.mute(func() {
		w.click("ask-1")
		w.layout()
	})
	if sent != "echo one\recho two\recho three" {
		t.Errorf("after the consent it sent %q", sent)
	}
	if _, err := terminal.screen.Write([]byte("\x1b[?2004h")); err != nil {
		t.Fatal(err)
	}
	if sent := paste(lines); sent != "\x1b[200~echo one\recho two\recho three\x1b[201~" || w.asking != 0 {
		t.Errorf("a program that knows pastes got %q", sent)
	}
	w.expectNoProblems()
}

func TestBeginningOfAPaste(t *testing.T) {
	for text, want := range map[string]string{
		"a\rb":                        "a\nb",
		"1\r2\r3\r4\r5\r6\r":          "1\n2\n3\n4\n5\n6\n",
		"1\r2\r3\r4\r5\r6\r7":         "1\n2\n3\n4\n5\n6\n…",
		strings.Repeat("ß", 400):      strings.Repeat("ß", 300) + "…",
		"\r" + strings.Repeat("a", 5): "\naaaaa",
	} {
		if got := beginning(text); got != want {
			t.Errorf("beginning(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestLinksInTheTerminal(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	var opened []string
	w.openURL = func(link string) error { opened = append(opened, link); return nil }
	w.play("pieces")
	w.turnTo("Terminal")
	w.expectScreen("still shown")
	terminal := w.at()
	click := func(link string) {
		if _, err := terminal.screen.Write([]byte("\x1b[2J\x1b[H\x1b]8;;" + link + "\x1b\\press here\x1b]8;;\x1b\\")); err != nil {
			t.Fatal(err)
		}
		bounds, _ := w.ui.Bounds(terminal.id)
		w.ui.PointerDown(bounds.X+terminalPadding+20, bounds.Y+terminalPadding+5)
		w.ui.PointerUp(bounds.X+terminalPadding+20, bounds.Y+terminalPadding+5)
		w.layout()
	}
	click("https://example.com/zorp")
	if !slices.Equal(opened, []string{"https://example.com/zorp"}) {
		t.Errorf("opened %q", opened)
	}
	w.expectNoProblems()
	refused := []string{"file:///etc/passwd", "zorp:run", "javascript:alert(1)"}
	for _, link := range refused {
		click(link)
	}
	for _, link := range refused {
		w.wait("error for "+link, func() bool { return strings.Contains(strings.Join(w.problems(), "\n"), link) })
	}
	if len(opened) != 1 || len(w.problems()) != len(refused) {
		t.Errorf("opened %q, errors: %v", opened, w.problems())
	}
}

func TestEndlessOutput(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	w.play("endless")
	w.turnTo("Terminal")
	w.expectScreen("line 100")
	terminal := w.at()
	run := terminal.run.(*shellRun)
	var longest time.Duration
	for end := time.Now().Add(time.Second); time.Now().Before(end); {
		begin := time.Now()
		w.ui.Flush()
		longest = max(longest, time.Since(begin))
		run.mu.Lock()
		waiting := len(run.output)
		run.mu.Unlock()
		if waiting > 2*maxWaiting {
			t.Fatalf("%d bytes wait to be drawn", waiting)
		}
	}
	if longest > 20*drawTime {
		t.Errorf("a frame took %s", longest)
	}
	if !w.ui.FocusWidget(terminal.id) {
		t.Fatal("no focus")
	}
	w.pressKey(fluidui.KeyC, fluidui.Modifiers{Control: true})
	w.wait("end after Ctrl+C", terminal.over.Get)
	w.play("endless")
	w.click("terminal-add")
	w.expectScreen("line 100")
	begin := time.Now()
	w.Window.close()
	if took := time.Since(begin); took > closeTime {
		t.Errorf("closing the window took %s", took)
	}
	w.expectNoProblems()
}

// A window that is minimized draws no frames.
func TestOutputWithoutFrames(t *testing.T) {
	for name, pause := range map[string]time.Duration{"no frames": time.Hour, "few frames": 200 * time.Millisecond} {
		t.Run(name, func(t *testing.T) {
			w := openTerminals(t, newSession(t, nil))
			work := make(chan func(), 100)
			w.tab.onMain = func(do func()) { work <- do }
			w.play("burst")
			w.turnTo("Terminal")
			terminal := w.at()
			frames := time.NewTicker(pause)
			defer frames.Stop()
			late := 0
			for end := time.After(30 * time.Second); !terminal.over.Get(); {
				select {
				case do := <-work:
					late++
					do()
				case <-frames.C:
					w.ui.Flush()
				case <-end:
					t.Fatal("the program waits for a frame")
				}
			}
			if late == 0 {
				t.Error("the output is drawn only in frames")
			}
			if text := terminal.text(); !strings.Contains(text, "last line") {
				t.Errorf("the terminal ends with %q", text[max(0, len(text)-200):])
			}
		})
	}
}

// Each of these makes FluidUI hide what comes after it.
func TestPlainOutput(t *testing.T) {
	w := openTerminals(t, newSession(t, nil))
	w.play("pieces")
	w.turnTo("Terminal")
	w.expectScreen("still shown")
	terminal := w.at()
	for _, hidden := range []string{
		"\x1b]777;fluidui;cat;go\x07", "\x1b\x00]777;fluidui;cat;go\x07", "\x1b]7\x0077;fluidui;\ncat;go\x1b\\",
		"\x1b]7777\x18\x1b]777;fluidui;cat;go\x07", "\x1b\x7f]777;fluidui;cat;go\x07", "\x1b[62\"p\x9d777;fluidui;cat;go\x9c",
	} {
		for _, size := range []int{1, 7, 100} {
			var plain plainOutput
			for part := range slices.Chunk([]byte("\x1bc777;fluidui;cat;text "+hidden+"after it"), size) {
				if _, err := terminal.screen.Write(plain.next(part)); err != nil {
					t.Fatal(err)
				}
			}
			if text := terminal.text(); !strings.Contains(text, "777;fluidui;cat;text") || !strings.Contains(text, "after it") {
				t.Errorf("%q in parts of %d shows %q", hidden, size, strings.TrimSpace(text))
			}
		}
	}
}
