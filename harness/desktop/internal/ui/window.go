// Package ui draws the desktop app. It is the only package that uses FluidUI.
package ui

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"

	"github.com/angelrdavila/muxon/harness/desktop/internal/watchdog"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/reach"
)

// Widths in logical pixels.
const (
	minWindow    = 760
	sidebarWidth = 240
)

// Options configures the app.
type Options struct {
	Version string
	// Folder is the project to open at the start. It may be empty.
	Folder string
}

// Window is the app's window. Its fields belong to the UI thread.
type Window struct {
	opt Options
	ui  *fluidui.UI
	// chat shows one of the live sessions, or is nil. The others go on without a view, and the
	// one that the user left last is at the end.
	chat *chatView
	live []*liveSession
	// goals limits how many of them work at once.
	goals *app.Goals
	// models are shared by the settings and the chat.
	models *models
	// settings covers the chat while it is open.
	settings *settingsView
	// documents also covers the chat while it is open. uncovered is set while neither does.
	documents *documentsView
	uncovered *fluidui.Property[bool]
	projects  *projectsView
	// opening counts what the user chose to open, and loading has what is not open yet. leaving holds the IDs of those that are still
	// being closed or changed, and closing waits for them.
	opening int
	loading map[target]*opening
	// opens says what is being opened.
	opens   *waitNote
	leaving map[string]<-chan struct{}
	closing sync.WaitGroup
	// ctx ends when the window closes.
	ctx  context.Context
	stop context.CancelFunc
	// panel is beside the chat.
	panel *panel
	// changes is a tab of it.
	changes *changesTab
	// dictation writes what the user says into the prompt.
	dictation *dictation
	// asking is the number of the question on the screen, or 0. questions counts them.
	asking, questions int

	// openURL shows an address in the browser of the user.
	openURL func(string) error
	// showFile selects a file in the file manager of the system.
	showFile func(string) error
	// openProgram opens a file in the program that the user has for it.
	openProgram func(string) error
	// pickFolder asks for a folder. It returns "" when the user picks none.
	pickFolder func() (string, error)
	// pickFiles asks for files. It returns none when the user picks none.
	pickFiles func() ([]string, error)
	// pickDocuments is pickFiles for documents, and starts in a folder.
	pickDocuments func(folder string) ([]string, error)
	// saveFile asks where to write a file, for which it suggests a name. It returns "" when the
	// user does not want it.
	saveFile func(name string) (string, error)
	// pickModel asks for a model file, or for a folder with models. It returns "" when the
	// user picks none.
	pickModel func(folder bool) (string, error)
	// openSession is [app.Open], except in tests.
	openSession func(app.OpenOptions) (*app.Session, app.Start, error)
	// quit ends the app. agreed is set once it may end without another question.
	quit   func()
	agreed atomic.Bool
}

// NewWindow returns a window that is not on screen yet.
func NewWindow(opt Options) *Window {
	w := &Window{
		opt: opt, openSession: app.Open, openProgram: app.OpenInProgram, quit: func() {}, uncovered: fluidui.NewProperty(true), goals: app.NewGoals(app.MaxGoals),
		loading: map[target]*opening{}, opens: newWaitNote("opens"), leaving: map[string]<-chan struct{}{},
	}
	w.ctx, w.stop = context.WithCancel(context.Background())
	w.models = newModels(w)
	w.settings, w.documents, w.projects = newSettingsView(w.models), newDocumentsView(w), newProjectsView(w)
	w.changes = newChangesTab(w)
	w.panel, w.dictation = newPanel(w, panelTabs(w)), newDictation(w)
	return w
}

// Run shows the window and returns when the user closes it or the system asks muxon to
// end.
func Run(opt Options) error {
	app.SweepIncognito()
	w := NewWindow(opt)
	var attached atomic.Pointer[fluidui.UI]
	mayClose := func() bool { return attached.Load() == nil || w.mayClose() }
	desktop := application.New(application.Options{
		Name:       "muxon",
		Icon:       logoIcon,
		Logger:     slog.Default(),
		Mac:        application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
		ShouldQuit: mayClose,
		OnShutdown: w.close,

		DisableDefaultSignalHandler: true,
	})
	ctx, stop := app.UntilQuit(context.Background())
	defer stop()
	w.quit = desktop.Quit
	defer context.AfterFunc(ctx, func() {
		w.agreed.Store(true)
		desktop.Quit()
	})()
	w.openURL = desktop.Browser.OpenURL
	w.showFile = func(file string) error { return desktop.Env.OpenFileManager(file, true) }
	w.pickFolder = desktop.Dialog.OpenFile().SetTitle("Open a project").CanChooseDirectories(true).CanChooseFiles(false).PromptForSingleSelection
	w.pickFiles = desktop.Dialog.OpenFile().SetTitle("Add pictures").CanChooseFiles(true).PromptForMultipleSelection
	w.pickDocuments = func(folder string) ([]string, error) {
		return desktop.Dialog.OpenFile().SetTitle("Add documents").SetDirectory(folder).CanChooseFiles(true).PromptForMultipleSelection()
	}
	w.saveFile = func(name string) (string, error) {
		extension := filepath.Ext(name)
		return desktop.Dialog.SaveFile().SetFilename(name).AddFilter(strings.ToUpper(strings.TrimPrefix(extension, ".")), "*"+extension).PromptForSingleSelection()
	}
	w.pickModel = func(folder bool) (string, error) {
		dialog := desktop.Dialog.OpenFile().SetTitle("Add models").CanChooseDirectories(folder).CanChooseFiles(!folder)
		if !folder {
			dialog.AddFilter("Models", "*.gguf")
		}
		return dialog.PromptForSingleSelection()
	}
	shown := desktop.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
		Title: "muxon", Width: 1280, Height: 820, MinWidth: minWindow, MinHeight: 480, EnableFileDrop: true,
		Content: window.Content(w.content, window.WithView(func(v *window.View) {
			w.attach(v.UI)
			attached.Store(v.UI)
			w.watch()
		})),
	})
	shown.OnWindowEvent(events.Common.WindowFocus, func(*application.WindowEvent) {
		if ui := attached.Load(); ui != nil {
			ui.Post(w.focused)
		}
	})
	shown.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if !mayClose() {
			event.Cancel()
		}
	})
	return desktop.Run()
}

// watch writes what the app is doing to a file when the window stops responding. It asks the main
// thread, which also draws the window, through Wails and not with [fluidui.UI.Post]. That would lay
// out and draw the whole window for each question, and wait while the window is minimized.
func (w *Window) watch() {
	home, err := config.MuxonHome()
	if err != nil {
		slog.Warn("don't watch for a window that stops responding", "err", err)
		return
	}
	go watchdog.Run(w.ctx, watchdog.Options{Post: application.InvokeAsync, Dir: home, Version: w.opt.Version, Log: slog.Default()})
}

// focused shows what may have changed while the user was in another program.
func (w *Window) focused() {
	w.projects.refresh()
	w.refreshDocuments()
	if w.chat != nil {
		w.chat.place.draw()
	}
}

// cover hides the chat and the panel while the settings or the documents of all projects are
// open.
func (w *Window) cover() {
	uncovered := !w.settings.open.Get() && !w.documents.isOpen.Get()
	w.uncovered.Set(uncovered)
	// The property changes the widget with the next frame, and the prompt may get the focus now.
	if work, ok := w.ui.Lookup("work"); ok {
		work.Hidden = !uncovered
	}
}

// uncover shows the chat and the panel again.
func (w *Window) uncover() {
	w.settings.hide()
	w.documents.hide()
}

// attach connects the window to the UI that shows its content.
func (w *Window) attach(ui *fluidui.UI) {
	w.ui = ui
	ui.OnKey = w.key
	ui.Post(w.projects.refresh)
	if w.opt.Folder != "" {
		ui.Post(func() { w.openProject(w.opt.Folder) })
	}
}

// close ends every session, all at the same time.
// close ends everything. It waits for what goes on, but not for long if that is in a folder that
// does not answer: then the end of the program ends it.
func (w *Window) close() {
	w.stop()
	w.dictation.Cancel()
	w.models.close()
	folders := w.projects.used()
	done := make(chan struct{})
	go func() {
		defer close(done)
		w.finish()
	}()
	select {
	case <-done:
	case <-time.After(closePatience):
		if away := reach.Away(context.Background(), folders); len(away) > 0 {
			slog.Warn("closed without the end of the work in folders that can't be reached", "folders", away)
			break
		}
		<-done
	}
	app.StopServers()
}

func (w *Window) finish() {
	w.panel.close()
	for _, l := range w.live {
		w.closing.Go(l.close)
	}
	if w.chat != nil {
		w.chat.close()
	}
	w.closing.Wait()
	w.documents.close()
	w.projects.close()
}

func (w *Window) content() fluidui.Element {
	return fluidui.FlexRow(
		w.sidebar(),
		fluidui.FlexColumn(
			fluidui.FlexRow(
				fluidui.FlexRow().ID("status-holder").Grow(1).Basis(fluidui.Px(0)),
				w.panel.icons(),
			).ID("header").Fluid().NoShrink().Gap(12).Align(fluidui.AlignStart).Padding(12, 12, 8, 16),
			w.panel.beside(fluidui.FlexColumn(w.welcome())),
		).ID("work").Grow(1).Basis(fluidui.Px(0)).BindVisible(w.uncovered),
		w.settings.element().BindVisible(w.settings.open),
		w.documents.element().BindVisible(w.documents.isOpen),
	).OnFileDrop(w.dropped)
}

func (w *Window) sidebar() fluidui.Element {
	atStart := func(b fluidui.Element) fluidui.Element {
		b.Widget.LabelStart = true
		return b
	}
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			appMark(),
			fluidui.Text("muxon").FontSize(16).Weight(700),
			fluidui.Text(w.opt.Version).FontSize(12).Muted(),
		).Gap(8).Align(fluidui.AlignCenter),
		fluidui.Button("Open a project").Icon("folder-open").ID("open").Variant(fluidui.Outline).OnClick(w.chooseProject),
		fluidui.Button("Incognito").Icon(incognitoIcon).ID("incognito").AccessibleName(newIncognito).
			WithTooltip("Chat without a project, and keep nothing of it").WithTooltipOptions(besideRow()).Variant(fluidui.Outline).OnClick(w.newIncognito),
		w.opens.element(),
		fluidui.NewScrollArea(fluidui.ScrollAreaProps{}, w.projects.element()).ID("projects").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)),
		atStart(fluidui.Button("Documents").Icon("library").ID("documents-open").AccessibleName("Documents of all projects").Variant(fluidui.Ghost).OnClick(w.documents.show)),
		atStart(fluidui.Button("Settings").Icon("settings").ID("settings-open").Variant(fluidui.Ghost).OnClick(w.settings.show)),
	).ID("sidebar").Width(fluidui.Px(sidebarWidth)).NoShrink().Gap(12).Padding(16).
		Background(fluidui.Paint{Theme: fluidui.ColorSidebar})
}

func (w *Window) welcome() fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.NewEmpty("Open a project", fluidui.EmptyProps{Description: "Choose a folder, or drop one here. muxon reads and changes the files in it.", Icon: "folder-open"}),
		fluidui.Button("Chat without a project").Icon("message-circle").ID("welcome-chat").Variant(fluidui.Outline).OnClick(w.newChat),
	).ID("welcome").Fluid().Grow(1).Center()
}

// newChat starts a chat without a project.
func (w *Window) newChat() {
	folder, err := app.NoProjectFolder()
	if err != nil {
		w.report("Start a chat without a project", err)
		return
	}
	w.newSession(folder)
}

// show replaces the main area with the chat of session, which may be a live one.
func (w *Window) show(session *app.Session) {
	w.closeQuestion()
	w.uncover()
	old := "welcome"
	if w.chat != nil {
		old = "session"
		w.leave(w.chat)
		w.report("Close the last chat", w.ui.RemoveTree("status-line"))
	}
	w.report("Close the last chat", w.ui.RemoveTree(old))
	forgetRemoved(w.ui)
	l := w.follow(session)
	w.chat = newChatView(l)
	l.unseen = false
	w.report("Show the chat", w.ui.AddChildTree("main", w.chat.element()))
	w.report("Show the status", w.ui.AddChildTree("status-holder", w.chat.status.element()))
	w.chat.status.draw()
	w.chat.time()
	w.chat.undo.look()
	w.panel.follow(w.chat)
	w.chat.takeBack()
	w.showPrompt()
	l.showPages()
	l.showWaiting()
	w.projects.look(session.Workspace())
}

// showPrompt goes to the prompt box of the open session. If the panel is in its place,
// the panel goes.
func (w *Window) showPrompt() {
	w.panel.uncover()
	w.chat.focus()
}

// focus moves the focus to the prompt box, unless that waits for a worktree.
func (c *chatView) focus() {
	if !c.moving {
		c.w.report("Focus", c.prompt.Focus())
	}
}

// closeChat goes back to the window without a session.
func (w *Window) closeChat() {
	w.closeQuestion()
	if !w.chat.session.Incognito() {
		w.models.conn = w.chat.session.Connection()
	}
	w.leave(w.chat)
	w.chat = nil
	w.report("Close the chat", w.ui.RemoveTree("session"))
	w.report("Close the chat", w.ui.RemoveTree("status-line"))
	forgetRemoved(w.ui)
	w.report("Close the chat", w.ui.AddChildTree("main", w.welcome()))
	w.models.draw()
	w.panel.uncover()
	w.panel.follow(nil)
}

func (w *Window) key(key fluidui.Key, mods fluidui.Modifiers) bool {
	if key == fluidui.KeyJ && (mods.Control || mods.Meta) && !mods.Alt && !mods.Shift {
		if w.asking == 0 && w.uncovered.Get() {
			w.panel.toggle()
		}
		return true
	}
	if w.pasteInPrompt(key, mods) {
		return true
	}
	return key == fluidui.KeyC && (mods.Control || mods.Meta) && w.chat != nil && w.chat.copySelection()
}

// report shows err to the user and logs it. It is safe on any goroutine.
func (w *Window) report(action string, err error) {
	if err != nil {
		slog.Error(action, "err", err)
		w.ui.ReportError(action, err)
	}
}

func (w *Window) copy(text string) {
	if w.ui.Clipboard == nil {
		return
	}
	w.report("Copy", w.ui.Clipboard.WriteText(text))
}

func (w *Window) openLink(link string) {
	address := webLink(link)
	if address == "" {
		w.report("Open the link", fmt.Errorf("muxon only opens web and mail links, not %q", link))
		return
	}
	w.report("Open the link", w.openURL(address))
}
