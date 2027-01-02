package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/db"
)

// projectNames returns the name of each folder, with its parent when two folders have
// the same name.
func projectNames(folders []string) []string {
	uses := map[string]int{}
	for _, folder := range folders {
		uses[app.ProjectName(folder)]++
	}
	names := make([]string, len(folders))
	for i, folder := range folders {
		names[i] = app.ProjectName(folder)
		if uses[names[i]] > 1 && !app.KnownNoProject(folder) {
			names[i] = filepath.Join(filepath.Base(filepath.Dir(folder)), names[i])
		}
	}
	return names
}

// forget takes a project out of the list. Its sessions in the background end, because nothing
// would show them any more. What runs in them is stopped only when the user agrees.
func (w *Window) forget(folder string) {
	hidden := slices.DeleteFunc(w.liveIn(folder), func(l *liveSession) bool { return l.view() != nil })
	w.stopFirst("Stop and remove the project", func() {
		for _, l := range hidden {
			w.end(l, nil)
		}
		w.report("Remove the project from the list", recent.Remove(folder))
		w.ui.Post(w.projects.refresh)
	}, hidden...)
}

// chooseProject lets the user pick a folder in the dialog of the system.
func (w *Window) chooseProject() {
	go func() {
		folder, err := w.pickFolder()
		if err != nil {
			w.report("Choose a folder", err)
			return
		}
		if folder != "" {
			w.ui.Post(func() { w.openProject(folder) })
		}
	}()
}

// dropped opens a dropped folder, or adds dropped files to the next goal.
func (w *Window) dropped(paths []string) error {
	go func() { w.report("Open what was dropped", w.take(paths)) }()
	return nil
}

// take is [Window.dropped] away from the UI thread.
func (w *Window) take(paths []string) error {
	isFile := func(path string) bool {
		info, err := os.Stat(path)
		return err == nil && !info.IsDir()
	}
	if len(paths) > 0 && !slices.ContainsFunc(paths, func(path string) bool { return !isFile(path) }) {
		w.ui.Post(func() { w.attachFiles(paths) })
		return nil
	}
	if slices.ContainsFunc(paths, isFile) {
		return errors.New("drop either pictures or one folder")
	}
	if len(paths) != 1 {
		return errors.New("drop one folder at a time")
	}
	w.ui.Post(func() { w.openProject(paths[0]) })
	return nil
}

// target is what the user wants to open: a saved session of a project, or a new one if
// session is empty. A new one is an incognito chat if incognito is set, and folder is empty then.
type target struct {
	folder, session string
	incognito       bool
}

// action is what opening it is called in an error.
func (to target) action() string {
	switch {
	case to.session != "":
		return "Open the session"
	case to.incognito:
		return "Start an incognito chat"
	case app.KnownNoProject(to.folder):
		return "Start a chat without a project"
	default:
		return "Open the project"
	}
}

// openProject shows a live session of the project in folder, or starts one if there is none.
func (w *Window) openProject(folder string) {
	w.knowing(folder, func() { w.openKnown(folder) })
}

// openKnown is [Window.openProject] once muxon knows which folder that is.
func (w *Window) openKnown(folder string) {
	live := w.liveIn(folder)
	if w.chat != nil && slices.Contains(live, w.chat.liveSession) {
		w.showChat()
		return
	}
	if len(live) > 0 {
		w.goBack(live[len(live)-1])
		return
	}
	w.load(target{folder: folder}, nil)
}

// worksIn reports whether the session works in the folder itself and not in a worktree of it, or
// has no project like all chats that folder stands for.
func (l *liveSession) worksIn(folder string) bool {
	return recent.Same(folder, l.session.Workspace()) || l.session.NoProject() && folder == l.session.Project()
}

// where says for a sentence where a session works.
func (l *liveSession) where() string {
	if l.session.Incognito() {
		return "an incognito chat"
	}
	if l.session.NoProject() {
		return "a chat without a project"
	}
	return l.session.Project()
}

// newSession starts another session in folder, unless the open one there has no goal
// yet.
func (w *Window) newSession(folder string) {
	w.knowing(folder, func() { w.startNew(folder, func() {}) })
}

// newInWorktree is newSession for a session that gets a worktree with its first goal.
func (w *Window) newInWorktree(folder string) {
	w.knowing(folder, func() {
		w.startNew(folder, func() { w.chat.place.choose(true) })
	})
}

// startNew calls then once the new session is on the screen.
func (w *Window) startNew(folder string, then func()) {
	if c := w.chat; c != nil && c.worksIn(folder) && c.isNew() && !c.moving {
		w.showChat()
		then()
		return
	}
	w.load(target{folder: folder}, func(shown bool) {
		if shown {
			then()
		}
	})
}

// openSaved opens a session that is listed under the project in folder, or shows it if it is
// live.
func (w *Window) openSaved(folder, id string) {
	on := target{folder: folder, session: id}
	if l := w.find(on); l != nil {
		w.goBack(l)
		return
	}
	w.load(on, nil)
}

// showChat goes back to the prompt of the open session.
func (w *Window) showChat() {
	w.uncover()
	w.projects.expandOpen()
	w.showPrompt()
}

// stopFirst calls do, which ends the sessions from. If a goal or a process runs in one, it
// asks first: stop is the label of the button that agrees.
func (w *Window) stopFirst(stop string, do func(), from ...*liveSession) {
	var working, names []string
	folder := ""
	for _, l := range from {
		folder = l.where()
		if l.session.Running() {
			working = append(working, "“"+l.session.Title()+"”")
		}
		names = append(names, l.processNames()...)
	}
	title, text := "Stop the running goal?", "muxon still works in "+folder+" on "+strings.Join(working, ", ")+". Files that it changed stay as they are."
	switch processes := strings.Join(names, ", "); {
	case len(working) == 0 && processes == "":
		do()
		return
	case len(working) == 0:
		title, text = "Stop what runs in the background?", "muxon started this in "+folder+", and it ends with the session: "+processes
	case processes != "":
		text += "\n\nThis also stops what runs in the background: " + processes
	}
	if len(working) > 1 {
		title = "Stop the running goals?"
	}
	w.ask(title, text,
		choice{label: "Keep it running"},
		choice{label: stop, variant: fluidui.Destructive, do: do})
}

// processNames are the processes that run in the session.
func (l *liveSession) processNames() []string {
	var names []string
	for _, p := range l.session.LiveProcesses() {
		names = append(names, p.Info().Name)
	}
	return names
}

// load opens a session and shows it, unless the user chose another one by then. It
// reads files, so most of it does not run on the UI thread. then, which may be nil, runs
// at the end, also when the session can't be opened. shown tells it whether the session is on
// the screen now. What runs in the present session goes on.
func (w *Window) load(to target, then func(shown bool)) {
	now := w.startOpening(to, then)
	if now == nil {
		return
	}
	left := w.leaving[to.session]
	opt := app.OpenOptions{Workspace: to.folder, Incognito: to.incognito, Version: w.opt.Version, ID: to.session, Connection: w.models.connection(), Goals: w.goals}
	go func() {
		if left != nil {
			<-left
		}
		session, start, err := w.openFolder(opt)
		inWorktree := false
		if err == nil && to.session == "" && !to.incognito {
			var unknown error
			inWorktree, unknown = app.StartsInWorktree(w.ctx, to.folder)
			w.report("Start the session", unknown)
		}
		posted := w.ui.Post(func() {
			if err != nil {
				if !now.over {
					w.report(to.action(), err)
				}
				w.endOpening(to, now, nil)
				return
			}
			if !w.endOpening(to, now, func() {
				w.follow(session).inWorktree = inWorktree
				w.present(session, start)
			}) {
				w.closing.Go(session.Close)
			}
		})
		if !posted && err == nil {
			session.Close()
		}
	}()
}

// archive takes a saved session out of the list. If it is open, a new session of its
// project takes its place.
func (w *Window) archive(from target) {
	w.retire(from, "Stop and archive", func() { w.change("Archive the session", from, app.Archive) })
}

// restore puts an archived session back into the list.
func (w *Window) restore(on target) {
	w.change("Restore the session", on, app.Restore)
}

// remove deletes a saved session for good when the user agrees. If it is on the screen, a new
// session of its project takes its place. The question also says what that stops, and which files
// go with a chat that has no project.
func (w *Window) remove(from target, saved state.Session) {
	if !app.KnownNoProject(from.folder) {
		w.askRemove(from, saved, "The files of the project stay as they are.")
		return
	}
	w.closing.Go(func() {
		lost := "The chat has no files."
		files, err := app.ChatFiles(w.projects.ctx, from.folder, from.session)
		switch {
		case err != nil:
			lost = "The folder of the chat is deleted too, and muxon can't tell what is in it: " + err.Error()
		case files != "":
			lost = "This also deletes " + files + ": " + filepath.Join(from.folder, from.session) + "\n\nCopy what you want to keep first."
		}
		w.ui.Post(func() { w.askRemove(from, saved, lost) })
	})
}

// askRemove asks for [Window.remove]. files says what happens to the files.
func (w *Window) askRemove(from target, saved state.Session, files string) {
	text := "“" + saved.Title + "”\n\nThe conversation is deleted for good, and changes that muxon made in this session can't be undone any more. " + files
	if saved.Branch != "" {
		text += "\n\nIts worktree stays too, with everything that changed there. It is on the branch " + saved.Branch + " in " + saved.Worktree
	}
	agree, do := "Delete", func() { w.retire(from, "Stop and delete", func() { w.erase(from) }) }
	stops := ""
	if l := w.find(from); l != nil {
		if l.session.Running() {
			stops = "\n\nmuxon still works on a goal in this session. Deleting it stops the goal."
		}
		if processes := l.processNames(); len(processes) > 0 {
			stops += "\n\nDeleting it stops what runs in the background: " + strings.Join(processes, ", ")
		}
	}
	if stops != "" {
		text += stops
		agree, do = "Stop and delete", func() { w.replace(from, func() { w.erase(from) }) }
	}
	w.ask("Delete this session?", text, choice{label: "Keep the session"}, choice{label: agree, variant: fluidui.Destructive, do: do})
}

// erase deletes a saved session, or what is left of one, without a question. One that is
// already gone is fine. When files can't be deleted, it asks what to do about them.
func (w *Window) erase(on target) {
	closed := func() {}
	if app.KnownNoProject(on.folder) {
		closed = w.closeTerminals(filepath.Join(on.folder, on.session))
	}
	w.change("Delete the session", on, func(ctx context.Context, workspace, id string) error {
		closed()
		err := app.Delete(ctx, workspace, id)
		if errors.Is(err, db.ErrNoSession) {
			return nil
		}
		if left, ok := errors.AsType[*app.LeftError](err); ok {
			slog.Error("delete the session", "err", err)
			w.ui.Post(func() { w.askLeft(on, left) })
			return nil
		}
		return err
	})
}

// askLeft says which files of a deleted session are still there. Until the user removes
// it from the list or it can be deleted, the session is listed as [state.Leftover].
func (w *Window) askLeft(on target, left *app.LeftError) {
	w.ask("Some of the session is left", "The conversation is deleted, but muxon could not delete everything else:\n\n"+left.Err.Error()+
		"\n\nThe session stays in the list, so that you can try again later. If you remove it from the list, muxon leaves these files where they are.",
		choice{label: "Keep it in the list"},
		choice{label: "Remove it from the list", variant: fluidui.Secondary, do: func() { w.change("Remove the session from the list", on, app.DeleteWithoutFiles) }},
		choice{label: "Try again", variant: fluidui.Default, do: func() { w.erase(on) }})
}

// retire is [Window.replace], but what runs in from is stopped only when the user agrees,
// with a button that has the label stop.
func (w *Window) retire(from target, stop string, then func()) {
	l := w.find(from)
	if l == nil {
		then()
		return
	}
	w.stopFirst(stop, func() { w.replace(from, then) }, l)
}

// replace ends from, if it is live, and calls then. If it is on the screen, a new session
// takes its place, or none if that can't be opened.
func (w *Window) replace(from target, then func()) {
	l := w.find(from)
	switch {
	case l == nil:
		then()
		return
	case l.view() == nil:
		w.end(l, nil)
		then()
		return
	}
	l.ending = true
	w.load(target{folder: from.folder}, func(bool) {
		if l.view() != nil {
			w.closeChat()
		}
		w.end(l, nil)
		then()
	})
}

// change does something to a saved session once nothing else writes to it, and reads the
// list again. action says what it does, for an error message.
func (w *Window) change(action string, on target, do func(ctx context.Context, workspace, id string) error) {
	w.hold(on, func() { w.report(action, do(w.projects.ctx, on.folder, on.session)) })
}

// hold runs work on a session away from the UI thread, after other such work on it, and
// reads the list again. Until then the session can't be opened.
func (w *Window) hold(on target, work func()) {
	before, done := w.leaving[on.session], make(chan struct{})
	w.leaving[on.session] = done
	w.closing.Go(func() {
		if before != nil {
			<-before
		}
		work()
		close(done)
		w.ui.Post(func() {
			if w.leaving[on.session] == done {
				delete(w.leaving, on.session)
			}
			w.projects.refresh()
		})
	})
}

// openFolder opens a session and puts its folder first in the list of projects.
func (w *Window) openFolder(opt app.OpenOptions) (*app.Session, app.Start, error) {
	if !opt.Incognito && !app.KnownNoProject(opt.Workspace) {
		info, err := os.Stat(opt.Workspace)
		if err == nil && !info.IsDir() {
			err = fmt.Errorf("%s is a file, not a folder", opt.Workspace)
		}
		if err != nil {
			return nil, app.Start{}, err
		}
	}
	session, start, err := w.openSession(opt)
	if err != nil {
		return nil, app.Start{}, err
	}
	if !opt.Incognito {
		w.remember(opt.Workspace)
		lookBriefly(w.ctx, session.Workspace())
	}
	return session, start, nil
}

// remember puts a folder first in the list of projects.
func (w *Window) remember(folder string) {
	if err := recent.Add(folder); err != nil {
		slog.Error("remember the project", "err", err)
	}
}

// present shows a session that was just opened, and what it needs from the user.
func (w *Window) present(session *app.Session, start app.Start) {
	w.show(session)
	w.projects.reveal = true
	w.projects.refresh()
	if start.Hint != "" {
		w.chat.note("No provider has a key yet. Open the settings to connect one.", true)
	}
	if start.Reconnect != "" {
		w.chat.connecting = start.Reconnect
		w.chat.status.draw()
		go w.reconnect(session, start.Reconnect)
	}
	if !session.Trusted() {
		w.askTrust(session, nil)
	}
}

// leave takes chat off the screen. Its session stays open if something runs in it or its goal
// waits for a worktree, or if it is an incognito chat, and is closed otherwise.
func (w *Window) leave(chat *chatView) {
	l := chat.liveSession
	w.dictation.leave(chat)
	chat.cancel()
	chat.giveBack()
	if l.ending || !l.session.Live() && !l.moving && l.waiting == nil && !l.session.Incognito() {
		w.end(l, chat.work.Wait)
		return
	}
	w.closing.Go(chat.work.Wait)
	w.live = append(slices.DeleteFunc(w.live, func(other *liveSession) bool { return other == l }), l)
	w.ui.Post(w.projects.refresh)
}

func (w *Window) reconnect(session *app.Session, provider string) {
	err := session.Reconnect(context.Background(), provider)
	if err != nil {
		slog.Error("connect", "provider", provider, "err", err)
	}
	w.ui.Post(func() {
		at := slices.IndexFunc(w.live, func(l *liveSession) bool { return l.session == session })
		if at < 0 {
			return
		}
		l := w.live[at]
		l.connecting = ""
		if err != nil {
			l.note("Could not connect to "+provider+": "+err.Error(), true)
		}
		if l.view() != nil {
			w.chat.status.draw()
			w.settings.follow()
		}
	})
}

// askTrust asks whether muxon may work in the workspace of session, and calls then,
// which may be nil, when it may.
func (w *Window) askTrust(session *app.Session, then func()) {
	trusted := func() {
		w.panel.follow(w.chat)
		if then != nil {
			then()
		}
	}
	l, notice := w.follow(session), ""
	l.await("The question whether you trust it waits for the project folder…", func(ctx context.Context) error {
		read := make(chan string, 1)
		err := unlessEnded(ctx, func() { read <- session.TrustNotice() })
		if err == nil {
			notice = <-read
		}
		return err
	}, func(err error) {
		if err != nil || l.view() == nil {
			return
		}
		w.askTrustIn(session.Workspace(), notice, func(save bool) {
			session.TrustOnce()
			if save {
				w.closing.Go(func() { w.report(trustNotSaved, session.Trust()) })
			}
			trusted()
		})
	})
}

const trustNotSaved = "Save the trust, which now holds for this session only"

// askTrustIn asks whether muxon may work in folder, and calls trusted when it may. save is
// whether that also holds later.
func (w *Window) askTrustIn(folder, notice string, trusted func(save bool)) {
	w.ask("Trust this workspace?", folder+"\n\n"+notice,
		choice{label: "Don't trust"},
		choice{label: "This session only", variant: fluidui.Secondary, do: func() { trusted(false) }},
		choice{label: "Trust", variant: fluidui.Default, do: func() { trusted(true) }})
}

// questionWidth is how many characters fit on a line of a question.
const questionWidth = 52

// choice is a button of a question. Without do it only closes the question.
type choice struct {
	label   string
	variant fluidui.Variant
	do      func()
}

// ask shows a question. The first choice must be the safe one: it has the focus, and
// Escape does the same.
func (w *Window) ask(title, text string, choices ...choice) {
	w.question(title, "ask-0", []fluidui.Element{fluidui.Text(breakLong(text, questionWidth)).FontSize(14).Muted().Fluid()}, choices)
}

// askText asks for a line of text, and suggests one. name says what the text is, and agree is
// the label of the button that calls do with it.
func (w *Window) askText(title, name, suggested, agree string, do func(string)) {
	text := fluidui.NewProperty(suggested)
	use := func() { do(strings.TrimSpace(text.Get())) }
	var answered func(func())
	input := fluidui.Input().ID("ask-text").Placeholder(name).AccessibleName(name).Fluid().BindValue(text)
	input.Widget.OnKey = func(key fluidui.Key, _ fluidui.Modifiers) bool {
		if key == fluidui.KeyEnter {
			answered(use)
		}
		return key == fluidui.KeyEnter
	}
	answered = w.question(title, "ask-text", []fluidui.Element{input}, []choice{{label: "Cancel"}, {label: agree, variant: fluidui.Default, do: use}})
}

// question shows a dialog with body above the choices, and the focus on one of its widgets. It
// returns what closes the dialog and then does something, or nothing if that is nil.
func (w *Window) question(title, focus string, body []fluidui.Element, choices []choice) (answered func(do func())) {
	w.closeQuestion()
	w.questions++
	number := w.questions
	w.asking = number
	answered = func(do func()) {
		w.ui.Post(func() {
			if w.asking != number {
				return
			}
			w.closeQuestion()
			if do != nil {
				do()
			}
		})
	}
	var buttons []fluidui.Element
	for i, c := range choices {
		variant := c.variant
		if variant == "" {
			variant = fluidui.Outline
		}
		buttons = append(buttons, fluidui.Button(c.label).ID(fmt.Sprintf("ask-%d", i)).Variant(variant).OnClick(func() { answered(c.do) }))
	}
	w.report("Ask", w.ui.AddTree(fluidui.NewDialog(fluidui.DialogProps{
		Title: title, HideClose: true, Options: fluidui.DialogOptions{StayOpen: true},
		OnOpenChange: func(open bool) {
			if !open {
				answered(nil)
			}
		},
	}, append(body, fluidui.FlexRow(buttons...).Gap(8))...).ID("ask")))
	w.report("Ask", w.ui.OpenOverlay("ask"))
	w.report("Ask", w.ui.Focus(focus))
	return answered
}

// closeQuestion removes the question that is shown, if there is one, without an answer.
func (w *Window) closeQuestion() {
	if w.asking == 0 {
		return
	}
	w.asking = 0
	w.report("Close the question", w.ui.CloseOverlay("ask"))
	w.report("Close the question", w.ui.RemoveTree("ask"))
}

// breakLong adds line breaks to words that are longer than width, such as paths,
// because FluidUI only breaks lines at spaces. It breaks after a character that is not
// a letter or digit when there is one.
func breakLong(text string, width int) string {
	var out strings.Builder
	length, start := 0, 0
	runes := []rune(text)
	flush := func(end int) {
		out.WriteString(string(runes[start:end]))
		start = end
	}
	for i, r := range runes {
		if unicode.IsSpace(r) {
			length = 0
			continue
		}
		if length++; length <= width {
			continue
		}
		cut := i
		for back := i; back > i-width/2 && back > start; back-- {
			if before := runes[back-1]; !unicode.IsLetter(before) && !unicode.IsDigit(before) {
				cut = back
				break
			}
		}
		flush(cut)
		out.WriteByte('\n')
		length = i - cut + 1
	}
	flush(len(runes))
	return out.String()
}
