package ui

import (
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/platform"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/process"
)

const (
	terminalFont = 12
	// terminalPadding is the space that FluidUI leaves on each side of the text.
	terminalPadding = 8
	// scrollback is how many lines above the screen are kept. FluidUI looks at each of
	// them for every character, so twice as many make output twice as slow.
	scrollback = 1000
	// maxCells is the most that FluidUI allows in a terminal.
	maxCells = 2_000_000
	// outputPart is how much is drawn before the time is checked again.
	outputPart = 2 << 10
	// settled is how long a terminal must keep a new size before its programs hear of it.
	// Each time costs text, because FluidUI cuts lines that no longer fit.
	settled = 100 * time.Millisecond
)

// terminalView is one terminal with a shell of the user or a process of the agent. Its
// fields belong to the UI thread.
type terminalView struct {
	tab     *terminalTab
	project *terminalProject
	id      string
	number  int
	screen  *fluidui.Terminal
	// proc is the process of the agent, or nil for a shell.
	proc *process.Process
	// run is what the terminal shows. It is nil until the size of the screen is known.
	run terminalRun
	// line is the height of a line of text. columns and rows are the present size.
	line          float64
	columns, rows int
	// place is what the size was worked out for, and settling waits until it stays.
	place    terminalPlace
	settling *time.Timer

	// pressed is the key that the screen is handling, or nil.
	pressed *fluidui.Modifiers
	// muted keeps what the screen sends from the programs.
	muted func(string)
	// copied is set after a Ctrl+C that copied, so that the next one ends the program.
	copied bool

	title, notice *fluidui.Property[string]
	// live is whether the process of the agent runs.
	listed, front, picked, over, live *fluidui.Property[bool]
}

// terminalPlace is what the size of a terminal depends on.
type terminalPlace struct {
	window        fluidui.Rect
	panel         float64
	drawn         int
	columns, rows int
}

func newTerminalView(tab *terminalTab, project *terminalProject, id string, number int) *terminalView {
	flag := func() *fluidui.Property[bool] { return fluidui.NewProperty(false) }
	t := &terminalView{
		tab: tab, project: project, id: id, number: number,
		title: fluidui.NewProperty(""), notice: fluidui.NewProperty(""),
		listed: flag(), front: flag(), picked: flag(), over: flag(), live: flag(),
	}
	t.settling = time.AfterFunc(settled, func() { tab.w.ui.Post(t.fit) })
	t.settling.Stop()
	return t
}

// name is what the user calls the terminal.
func (t *terminalView) name() string {
	if t.proc != nil {
		return t.proc.Info().Name
	}
	return fmt.Sprintf("Terminal %d", t.number)
}

// button returns the button that shows the terminal.
func (t *terminalView) button() fluidui.Element {
	icon := "terminal"
	if t.proc != nil {
		icon = "bot"
	}
	return fluidui.Toggle(t.name()).Icon(icon).BindText(t.title).ID(t.id + "-button").Small().NoShrink().
		BindChecked(t.picked).OnChange(func(bool) { t.tab.w.ui.Post(func() { t.tab.pick(t) }) }).BindVisible(t.listed)
}

func (t *terminalView) element() fluidui.Element {
	fill := fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)}
	actions := []fluidui.SelectOption{{Value: "copy", Label: "Copy"}, {Value: "paste", Label: "Paste"}}
	button := fluidui.Button("Start a new one").ID(t.id + "-again").OnClick(t.again)
	below := t.over
	if t.proc != nil {
		actions = actions[:1]
		button = fluidui.Button("Stop").Icon("square").ID(t.id + "-stop").AccessibleName("Stop " + t.name()).OnClick(t.stop).BindVisible(t.live)
		below = t.listed
	}
	return fluidui.FlexColumn(
		fluidui.NewContextMenu(fluidui.ContextMenuProps{
			Options: actions, OnAction: t.act,
		}, fluidui.NewTerminal(fluidui.TerminalOptions{
			Flex: &fill, FontSize: terminalFont, Scrollback: scrollback, Rows: 1,
			OnInput: t.input, OnResponse: t.reply, OnResize: t.resized, OnLink: t.tab.w.openLink,
		}).ID(t.id).Into(&t.screen).AccessibleName(t.name())).
			ID(t.id+"-menu").WithTabStop(func() bool { return false }).WithFlex(fill),
		fluidui.FlexRow(
			fluidui.Text("").BindText(t.notice).ID(t.id+"-notice").FontSize(13).Grow(1).Basis(fluidui.Px(0)),
			button.Variant(fluidui.Outline).Small().NoShrink(),
		).Gap(8).Align(fluidui.AlignCenter).NoShrink().BindVisible(below),
	).ID(t.id + "-holder").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).Gap(8).BindVisible(t.front).WithBeforeLayout(t.arrange)
}

// mounted connects the screen once it is in the window. It has a single line then.
func (t *terminalView) mounted() {
	root := t.screen.Root()
	t.line = root.ContentHeight - 2*terminalPadding
	keys := root.OnKey
	root.OnKey = func(key fluidui.Key, mods fluidui.Modifiers) bool { return t.key(key, mods, keys) }
	root.EditCommands = func() fluidui.EditCommand {
		var can fluidui.EditCommand
		if t.selection() != "" {
			can |= fluidui.EditCopy
		}
		if t.proc == nil {
			can |= fluidui.EditPaste
		}
		return can
	}
}

// removed ends the shell because the terminal goes.
func (t *terminalView) removed() {
	t.settling.Stop()
	t.front.Set(false)
	t.tab.end(t.run)
}

// draw shows whether the terminal belongs to the open project and is the one to see.
func (t *terminalView) draw(open bool) {
	title, ended := t.name(), t.over.Get()
	if t.proc != nil {
		info := t.proc.Info()
		ended = !info.Live()
		t.live.Set(info.Live())
		t.notice.Set(app.ProcessCommand(info) + " · " + app.DescribeProcess(info))
	}
	if ended {
		title += " (ended)"
	}
	t.title.Set(title)
	t.listed.Set(open)
	t.picked.Set(t.project.at == t)
	t.front.Set(open && t.project.at == t)
}

// arrange looks whether the terminal needs another size. It runs before every layout and
// sees the result of the last one.
func (t *terminalView) arrange(ui *fluidui.UI, _ *fluidui.Widget) {
	place := terminalPlace{window: ui.Viewport, panel: t.tab.w.panel.side, drawn: t.tab.drawn}
	place.columns, place.rows = t.space()
	switch {
	case place == t.place:
		return
	case t.run == nil:
		ui.Post(t.fit)
	default:
		t.settling.Reset(settled)
	}
	t.place = place
}

// space returns how much text fits on the screen, or 0 before the first layout.
func (t *terminalView) space() (columns, rows int) {
	bounds := t.screen.Root().Bounds
	if bounds.W <= 0 || bounds.H <= 0 || t.line <= 0 {
		return 0, 0
	}
	rows = max(1, int((bounds.H-2*terminalPadding)/t.line))
	columns = max(2, int((bounds.W-2*terminalPadding)/fluidui.TerminalCellWidth(terminalFont)))
	return min(columns, maxCells/(rows+scrollback)), rows
}

// fit gives the terminal the size that it has on the screen, and starts the shell when
// there is none yet.
func (t *terminalView) fit() {
	columns, rows := t.space()
	if columns == 0 || !t.tab.onScreen || !t.front.Get() {
		t.place = terminalPlace{}
		return
	}
	if columns != t.columns || rows != t.rows {
		t.columns, t.rows = columns, rows
		t.tab.w.report("Resize the terminal", t.screen.Resize(columns, rows))
		if t.run != nil {
			t.tab.w.report("Resize the terminal", t.run.resize(columns, rows))
		}
	}
	if t.run == nil && t.proc != nil {
		t.run = &processRun{proc: t.proc}
		t.tab.wake()
	}
	if t.run == nil && t.tab.c.session.Trusted() {
		t.run = runShell(t.tab.start, platform.ShellOptions{
			Dir: t.project.folder, Columns: columns, Rows: rows,
			Env: []string{"TERM=xterm-256color", "COLORTERM=truecolor", "TERM_PROGRAM=muxon", "TERM_PROGRAM_VERSION=" + t.tab.w.opt.Version},
		}, t.tab.wake)
	}
}

// resized gives the terminal its size back after a program changed it.
func (t *terminalView) resized(int, int) {
	t.columns, t.rows = 0, 0
	t.settling.Reset(settled)
}

// again starts a new shell in place of the one that ended. The session can be another one
// than before, which is not trusted.
func (t *terminalView) again() {
	if session := t.tab.c.session; !session.Trusted() {
		t.tab.w.askTrust(session, t.again)
		return
	}
	const cancelAndReset = "\x18\x1bc"
	_, err := t.screen.Write([]byte(cancelAndReset))
	t.tab.w.report("Clear the terminal", err)
	t.tab.end(t.run)
	t.run = nil
	t.columns, t.rows = 0, 0
	t.over.Set(false)
	t.fit()
	t.tab.draw()
	t.tab.focus()
}

// stop ends the process of the agent.
func (t *terminalView) stop() {
	t.tab.closing.Go(t.proc.StopByUser)
	t.tab.focus()
}

// drawOutput shows a part of the output, and reports whether there was some.
func (t *terminalView) drawOutput() bool {
	if t.run == nil || t.over.Get() {
		return false
	}
	output, end := t.run.take(outputPart)
	if len(output) > 0 {
		_, err := t.screen.Write(output)
		t.tab.w.report("Show the output", err)
		return true
	}
	if end != nil {
		t.ended(*end)
	}
	return false
}

// ended says how the shell or the process ended.
func (t *terminalView) ended(end shellEnd) {
	notice := fmt.Sprintf("%s ended with exit code %d.", end.name, end.code)
	switch {
	case t.proc != nil:
		notice = end.name + " " + app.DescribeProcess(t.proc.Info())
	case end.err != nil:
		notice = "There is no shell: " + end.err.Error()
	}
	t.notice.Set(notice)
	t.over.Set(true)
	t.tab.draw()
	if t.tab.onScreen && t.front.Get() {
		t.tab.w.ui.Announce(notice)
	}
}

// send gives the programs text.
func (t *terminalView) send(text string) {
	if t.muted != nil {
		t.muted(text)
		return
	}
	if t.run != nil && !t.over.Get() {
		t.tab.w.report("Type in the terminal", t.run.send(text))
	}
}

// reply gives a program what the screen answers. FluidUI wraps its answer to "CSI ? 4 m",
// a control sequence, as if it was the answer to another question. A program that asks,
// such as vim, takes that for keys.
func (t *terminalView) reply(text string) {
	if sequence, ok := strings.CutPrefix(text, "\x1bP1$r\x1b["); ok {
		text = "\x1b[" + strings.TrimSuffix(sequence, "\x1b\\")
	}
	t.send(text)
}

// input takes what the screen makes of keys, text and the mouse. Typing scrolls down to
// the prompt.
func (t *terminalView) input(text string) {
	if t.pressed != nil && t.pressed.Alt && (text == "\x7f" || text == "\b" || text == "\r") {
		text = "\x1b" + text
	}
	if typed, ok := strings.CutPrefix(text, "\x1b"); ok && platform.AltTypes && t.pressed == nil && utf8.RuneCountInString(typed) == 1 {
		text = typed
	}
	if t.muted == nil && (t.pressed != nil || !strings.HasPrefix(text, "\x1b")) {
		t.tab.w.report("Scroll the terminal", t.screen.SetFollowOutput(true))
	}
	t.send(text)
}

// mute runs do, and returns what the screen would have sent to the programs.
func (t *terminalView) mute(do func()) string {
	var sent strings.Builder
	before := t.muted
	t.muted = func(text string) { sent.WriteString(text) }
	defer func() { t.muted = before }()
	do()
	return sent.String()
}

// key handles the keys that are not for the programs, and leaves others to next. The space
// bar comes as text too, and FluidUI must not scroll with it.
func (t *terminalView) key(key fluidui.Key, mods fluidui.Modifiers, next func(fluidui.Key, fluidui.Modifiers) bool) bool {
	copied := t.copied
	t.copied = false
	switch {
	case t.tab.w.key(key, mods):
		return true
	case key == fluidui.KeyTab && (mods.Control || t.proc != nil):
		return false
	case copies(key, mods):
		t.copy()
		return true
	case pastes(key, mods):
		t.paste()
		return true
	case platform.ControlCopies && interrupts(key, mods) && !copied && t.copy():
		t.copied = true
		t.unselect()
		return true
	case mods.Meta:
		return false
	}
	t.pressed = &mods
	defer func() { t.pressed = nil }()
	if word := toWord(key, mods); word != "" {
		t.input(word)
		return true
	}
	return next(key, mods) || key == fluidui.KeySpace
}

// toWord returns what goes from word to word with Alt and an arrow, where FluidUI has no
// meaning for that because Alt types characters.
func toWord(key fluidui.Key, mods fluidui.Modifiers) string {
	if !platform.AltTypes || mods != (fluidui.Modifiers{Alt: true}) {
		return ""
	}
	return map[fluidui.Key]string{fluidui.KeyLeft: "\x1bb", fluidui.KeyRight: "\x1bf"}[key]
}

// interrupts reports whether a key ends the program in front.
func interrupts(key fluidui.Key, mods fluidui.Modifiers) bool {
	return key == fluidui.KeyC && mods == fluidui.Modifiers{Control: true}
}

// copies reports whether a key copies in the terminals of every system.
func copies(key fluidui.Key, mods fluidui.Modifiers) bool {
	return key == fluidui.KeyC && (mods == fluidui.Modifiers{Meta: true} || mods == fluidui.Modifiers{Control: true, Shift: true}) ||
		key == fluidui.KeyInsert && mods == fluidui.Modifiers{Control: true}
}

// pastes reports whether a key pastes in the terminals of this system.
func pastes(key fluidui.Key, mods fluidui.Modifiers) bool {
	return key == fluidui.KeyV && (mods == fluidui.Modifiers{Meta: true} || mods == fluidui.Modifiers{Control: true, Shift: true}) ||
		key == fluidui.KeyV && platform.ControlCopies && mods == fluidui.Modifiers{Control: true} ||
		key == fluidui.KeyInsert && mods == fluidui.Modifiers{Shift: true}
}

// act does what the user picked in the menu.
func (t *terminalView) act(action string) {
	if action == "copy" {
		t.copy()
	} else {
		t.paste()
	}
	if t.tab.w.asking == 0 {
		t.tab.focus()
	}
}

// heldText is a clipboard that the system does not see.
type heldText struct{ text string }

func (h *heldText) ReadText() (string, error)   { return h.text, nil }
func (h *heldText) WriteText(text string) error { h.text = text; return nil }

// selection returns the selected text, without the spaces with which FluidUI fills the
// lines.
func (t *terminalView) selection() string {
	ui, held := t.tab.w.ui, &heldText{}
	clipboard := ui.Clipboard
	ui.Clipboard = held
	defer func() { ui.Clipboard = clipboard }()
	if !t.screen.CopySelection() {
		return ""
	}
	lines := strings.Split(held.text, "\n")
	for i := range lines {
		lines[i] = strings.TrimRight(lines[i], " ")
	}
	return strings.Join(lines, "\n")
}

// copy reports whether there was something to copy.
func (t *terminalView) copy() bool {
	text := t.selection()
	if text == "" {
		return false
	}
	t.tab.w.copy(text)
	return true
}

// unselect removes the selection, with a click that no program sees.
func (t *terminalView) unselect() {
	root := t.screen.Root()
	t.mute(func() {
		for _, phase := range []fluidui.PointerPhase{fluidui.PointerPress, fluidui.PointerCancel} {
			root.OnPointer(fluidui.PointerEvent{Phase: phase, Target: root.ID, Bounds: root.Bounds})
		}
	})
}

func (t *terminalView) paste() {
	if t.proc != nil {
		return
	}
	t.tab.w.ui.ReadClipboardText(func(text string, err error) {
		if err != nil {
			t.tab.w.report("Paste", err)
			return
		}
		t.insert(pasteable(text))
	})
}

// insert pastes text. Several lines need a program that can tell them from typed ones, as
// most shells do, or the consent of the user, because each would run at once.
func (t *terminalView) insert(text string) {
	paste := func() { t.tab.w.report("Paste", t.screen.SendPaste(text)) }
	switch {
	case text == "" || t.run == nil || t.over.Get():
	case !strings.Contains(text, "\r") || t.mute(func() { t.tab.w.report("Paste", t.screen.SendPaste("")) }) != "":
		paste()
	default:
		t.tab.w.ask("Paste several lines?", "The program in the terminal takes each line as if you had typed it and pressed Enter:\n\n"+beginning(text),
			choice{label: "Don't paste"}, choice{label: "Paste", do: paste})
	}
}

// pasteable returns text as if it was typed: with the Enter key between lines, and without
// characters that control the terminal.
func pasteable(text string) string {
	text = strings.NewReplacer("\r\n", "\r", "\n", "\r").Replace(text)
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\t' && r != '\r' {
			return -1
		}
		return r
	}, text)
}

// beginning returns the first lines of text for a question.
func beginning(text string) string {
	const lines, length = 6, 300
	parts := strings.SplitAfterN(text, "\r", lines+1)
	short := []rune(strings.Join(parts[:min(lines, len(parts))], ""))
	short = short[:min(length, len(short))]
	out := strings.ReplaceAll(string(short), "\r", "\n")
	if len(string(short)) < len(text) {
		out += "…"
	}
	return out
}
