package ui

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/desktop/internal/platform"
	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/internal/process"
)

const (
	// drawTime is how much of a frame may go into drawing output.
	drawTime = 8 * time.Millisecond
	// noFrame is how long output waits for a frame. A window that is minimized or covered
	// has few or none, and its programs must not wait for them, so it then draws for
	// idleTime without one.
	noFrame  = 40 * time.Millisecond
	idleTime = 30 * time.Millisecond
	// closeTime is how long the window waits at its end for the programs to end.
	closeTime = 4 * time.Second
)

// terminalTab holds the terminals of the user, and one for each process that the agent
// runs in the background. Those of the user belong to a project, and keep running while the
// user looks at something else, also at another project. The agent does not know them. Those
// of the agent belong to the session. Its fields belong to the UI thread.
type terminalTab struct {
	w *Window
	// c is the open session, or nil.
	c        *chatView
	onScreen bool
	// projects are all that were open, and open is the one of c, or nil.
	projects []*terminalProject
	open     *terminalProject
	// made counts the terminals, and drawn the changes of what is around them.
	made, drawn int
	// known are the processes of c with their terminals, which are nil once the user closed
	// them. states is what they did when they were last drawn, and unwatch, which can be
	// nil, ends the news about them.
	known   map[*process.Process]*terminalView
	states  []process.State
	unwatch func()

	// start is [platform.StartShell], except in tests.
	start func(platform.ShellOptions) (*platform.Shell, error)
	// onMain runs work on the UI thread without a frame.
	onMain func(func())
	// closing are the shells that are being ended.
	closing sync.WaitGroup
	output  outputSignal

	about, elsewhere                                       *fluidui.Property[string]
	hasAbout, needsTrust, hasProject, hasAny, hasElsewhere *fluidui.Property[bool]
}

// terminalProject is a folder with its terminals. at is the one on the screen, or nil if
// there is none.
type terminalProject struct {
	folder string
	all    []*terminalView
	at     *terminalView
}

func newTerminalTab(w *Window) *terminalTab {
	flag := func() *fluidui.Property[bool] { return fluidui.NewProperty(false) }
	v := &terminalTab{
		w: w, start: platform.StartShell, onMain: onMainThread, known: map[*process.Process]*terminalView{},
		about: fluidui.NewProperty(""), elsewhere: fluidui.NewProperty(""),
		hasAbout: flag(), needsTrust: flag(), hasProject: flag(), hasAny: flag(), hasElsewhere: flag(),
	}
	v.output.late = time.AfterFunc(noFrame, func() { v.onMain(v.drawWithoutFrame) })
	v.output.late.Stop()
	v.draw()
	return v
}

func onMainThread(do func()) {
	if application.Get() != nil {
		application.InvokeAsync(do)
	}
}

func (v *terminalTab) label() (string, lucide.Icon) { return "Terminal", lucide.Terminal }

func (v *terminalTab) element() fluidui.Element {
	icon := func(id, name, icon string, do func()) fluidui.Element {
		return fluidui.Button("").Icon(icon).ID(id).AccessibleName(name).WithTooltip(name).Variant(fluidui.Ghost).Small().NoShrink().OnClick(do)
	}
	line := func(id string, text *fluidui.Property[string], shown *fluidui.Property[bool]) fluidui.Element {
		return fluidui.Text("").BindText(text).ID(id).FontSize(13).Muted().Fluid().NoShrink().BindVisible(shown)
	}
	return fluidui.FlexColumn(
		line("terminal-about", v.about, v.hasAbout),
		fluidui.Button("Trust this folder").ID("terminal-trust").Variant(fluidui.Outline).Small().AlignSelf(fluidui.AlignStart).NoShrink().
			OnClick(func() { v.w.askTrust(v.c.session, nil) }).BindVisible(v.needsTrust),
		fluidui.FlexRow(
			fluidui.FlexRow().ID("terminal-list").Wrap().Gap(4).Grow(1).Basis(fluidui.Px(0)),
			icon("terminal-add", "New terminal", "plus", v.addAsked),
			icon("terminal-close", "Close this terminal", "x", func() { v.remove(v.open.at) }).BindVisible(v.hasAny),
		).Gap(4).NoShrink().BindVisible(v.hasProject),
		fluidui.FlexColumn().ID("terminal-screens").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)),
		fluidui.Text("Ctrl+Tab leaves the terminal").ID("terminal-hint").FontSize(12).Muted().Fluid().NoShrink().BindVisible(v.hasAny),
		line("terminal-elsewhere", v.elsewhere, v.hasElsewhere),
	).ID("terminal").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).Gap(8)
}

func (v *terminalTab) shown() {
	v.onScreen = true
	v.first()
}

func (v *terminalTab) hidden() { v.onScreen = false }

// typing is false for a process of the agent, because nothing can be typed into it.
func (v *terminalTab) typing() bool {
	return v.onScreen && v.open != nil && v.open.at != nil && v.open.at.proc == nil && v.w.ui.Focused() == v.open.at.id
}

func (v *terminalTab) follow(c *chatView) {
	if c != v.c {
		v.forgetProcesses()
		if c != nil {
			v.unwatch = c.session.WatchProcesses(v.wake)
		}
	}
	v.c, v.open = c, nil
	if c != nil {
		v.open = v.project(c.session.Workspace())
	}
	v.syncProcesses()
	v.first()
	v.draw()
}

// closeTerminals closes the terminals of the user in a folder that is about to be deleted. It
// returns what waits until their programs have ended.
func (w *Window) closeTerminals(folder string) (wait func()) {
	wait = func() {}
	for _, tab := range w.panel.tabs {
		v, ok := tab.(*terminalTab)
		if !ok {
			continue
		}
		at := slices.IndexFunc(v.projects, func(p *terminalProject) bool { return recent.Same(p.folder, folder) })
		if at < 0 {
			continue
		}
		for _, t := range slices.Clone(v.projects[at].all) {
			v.drop(t)
		}
		v.draw()
		wait = v.closing.Wait
	}
	return wait
}

// project returns the terminals of a folder.
func (v *terminalTab) project(folder string) *terminalProject {
	for _, p := range v.projects {
		if recent.Same(p.folder, folder) {
			return p
		}
	}
	p := &terminalProject{folder: folder}
	v.projects = append(v.projects, p)
	return p
}

// first opens a terminal if the user looks at a project that has none.
func (v *terminalTab) first() {
	if v.onScreen && v.open != nil && len(v.open.all) == 0 && v.c.session.Trusted() {
		v.add()
	}
}

// addAsked opens another terminal because the user wants one.
func (v *terminalTab) addAsked() {
	if v.c.session.Trusted() {
		v.add()
		v.focus()
		return
	}
	another := len(v.open.all) > 0
	v.w.askTrust(v.c.session, func() {
		if another {
			v.add()
		}
		v.focus()
	})
}

// add opens a terminal in the open project.
func (v *terminalTab) add() {
	number := 1
	for _, t := range v.open.all {
		number = max(number, t.number+1)
	}
	v.made++
	v.c.session.KeepFolder()
	if t := newTerminalView(v, v.open, fmt.Sprintf("terminal-%d", v.made), number); v.put(t) {
		v.open.at = t
		v.draw()
	}
}

// put adds a terminal to the window and the open project, and reports whether it could.
func (v *terminalTab) put(t *terminalView) bool {
	if err := v.w.ui.AddChildTree("terminal-screens", t.element()); err != nil {
		v.w.report("Open a terminal", err)
		return false
	}
	v.w.report("Open a terminal", v.w.ui.AddChildTree("terminal-list", t.button()))
	t.mounted()
	v.open.all = append(v.open.all, t)
	return true
}

// pick shows a terminal of the open project.
func (v *terminalTab) pick(t *terminalView) {
	if t.project != v.open {
		return
	}
	v.open.at = t
	v.draw()
	v.focus()
}

// focus goes to the terminal on the screen, or to the button for a new one.
func (v *terminalTab) focus() {
	v.w.ui.Post(func() {
		switch {
		case !v.onScreen || v.open == nil:
		case v.open.at != nil:
			v.w.ui.FocusWidget(v.open.at.id)
		default:
			v.w.ui.FocusWidget("terminal-add")
		}
	})
}

// remove closes a terminal and ends its programs.
func (v *terminalTab) remove(t *terminalView) {
	if t.proc != nil {
		v.known[t.proc] = nil
		v.c.dismissed[t.proc] = true
		v.closing.Go(t.proc.StopByUser)
	}
	v.drop(t)
	v.draw()
	v.focus()
}

// drop takes a terminal out of the window.
func (v *terminalTab) drop(t *terminalView) {
	p := t.project
	at := slices.Index(p.all, t)
	p.all = slices.Delete(p.all, at, at+1)
	if p.at = nil; len(p.all) > 0 {
		p.at = p.all[min(at, len(p.all)-1)]
	}
	t.removed()
	v.w.report("Close the terminal", v.w.ui.RemoveTree(t.id+"-button"))
	v.w.report("Close the terminal", v.w.ui.RemoveTree(t.id+"-holder"))
	forgetRemoved(v.w.ui)
}

// end ends a shell away from the UI thread.
func (v *terminalTab) end(run terminalRun) {
	if run != nil {
		v.closing.Go(func() { v.w.report("Close the terminal", run.close()) })
	}
}

func (v *terminalTab) close() {
	if v.unwatch != nil {
		v.unwatch()
	}
	v.output.close()
	for _, p := range v.projects {
		for _, t := range p.all {
			t.removed()
		}
	}
	done := make(chan struct{})
	go func() {
		v.closing.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(closeTime):
		slog.Error("programs of a terminal are left")
	}
}

// draw shows what changed around the terminals.
func (v *terminalTab) draw() {
	v.drawn++
	var others []string
	for _, p := range v.projects {
		running := false
		for _, t := range p.all {
			running = running || !t.over.Get()
			t.draw(p == v.open)
		}
		if running && p != v.open {
			others = append(others, p.folder)
		}
	}
	v.hasProject.Set(v.open != nil)
	v.hasAny.Set(v.open != nil && len(v.open.all) > 0)
	v.needsTrust.Set(v.c != nil && !v.c.session.Trusted())
	about := ""
	switch {
	case v.open == nil:
		about = "Open a project to use a terminal in it."
	case v.needsTrust.Get():
		about = "A shell can run programs from the folder it starts in, for example to show its prompt, so muxon starts one only in a folder that you trust."
	case !v.hasAny.Get():
		about = "No terminal is open in this project."
	}
	v.about.Set(about)
	v.hasAbout.Set(about != "")
	v.elsewhere.Set("Terminals of other projects still run: " + strings.Join(projectNames(others), ", "))
	v.hasElsewhere.Set(len(others) > 0)
}

// outputSignal tells the UI thread, once for all terminals, that there is output to draw.
type outputSignal struct {
	mu sync.Mutex
	// waiting is set until the output is drawn, and posted until the next frame.
	waiting, posted, closed bool
	// late draws the output when no frame does.
	late *time.Timer
}

// set reports whether the next frame must still be asked to draw.
func (s *outputSignal) set() (post bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.waiting || s.closed {
		return false
	}
	s.waiting = true
	s.late.Reset(noFrame)
	post = !s.posted
	s.posted = true
	return post
}

// clear reports whether there is something to draw.
func (s *outputSignal) clear() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	waiting := s.waiting && !s.closed
	s.waiting = false
	s.late.Stop()
	return waiting
}

// framed says that the frame came.
func (s *outputSignal) framed() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.posted = false
}

func (s *outputSignal) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	s.late.Stop()
}

// wake draws new output soon. It is safe on any goroutine.
func (v *terminalTab) wake() {
	if v.output.set() {
		v.w.ui.Post(func() {
			v.output.framed()
			v.drawOutput(drawTime)
		})
	}
}

func (v *terminalTab) drawWithoutFrame() { v.drawOutput(idleTime) }

// drawOutput gives every terminal a part of its output in turn until the time is up. What
// is left has to wait, and the programs with it.
func (v *terminalTab) drawOutput(limit time.Duration) {
	if !v.output.clear() {
		return
	}
	v.syncProcesses()
	for end := time.Now().Add(limit); ; {
		more := false
		for _, p := range v.projects {
			for _, t := range p.all {
				more = t.drawOutput() || more
			}
		}
		if !more {
			return
		}
		if time.Now().After(end) {
			v.wake()
			return
		}
	}
}
