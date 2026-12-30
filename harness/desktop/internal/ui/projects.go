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

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/recent"
	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/db"
)

// projectNames returns the name of each folder, with its parent when two folders have
// the same name.
func projectNames(folders []string) []string {
	uses := map[string]int{}
	for _, folder := range folders {
		uses[filepath.Base(folder)]++
	}
	names := make([]string, len(folders))
	for i, folder := range folders {
		names[i] = filepath.Base(folder)
		if uses[names[i]] > 1 {
			names[i] = filepath.Join(filepath.Base(filepath.Dir(folder)), names[i])
		}
	}
	return names
}

func (w *Window) forget(folder string) {
	w.report("Remove the project from the list", recent.Remove(folder))
	w.ui.Post(w.projects.refresh)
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
// session is empty.
type target struct{ folder, session string }

// openProject starts a session in folder, unless one is open there.
func (w *Window) openProject(folder string) {
	if w.chat != nil && recent.Same(folder, w.chat.session.Workspace()) {
		w.showChat()
		return
	}
	w.open(target{folder: folder})
}

// newSession starts another session in folder, unless the open one there has no goal
// yet.
func (w *Window) newSession(folder string) {
	if w.chat != nil && recent.Same(folder, w.chat.session.Workspace()) && w.chat.session.Title() == "" {
		w.showChat()
		return
	}
	w.open(target{folder: folder})
}

// openSaved opens a session that is listed under the project in folder.
func (w *Window) openSaved(folder, id string) {
	if open := w.shownSession(); open.Folder == folder && open.ID == id {
		w.showChat()
		return
	}
	w.open(target{folder: folder, session: id})
}

// showChat goes back to the prompt of the open session.
func (w *Window) showChat() {
	w.settings.hide()
	w.projects.expandOpen()
	w.showPrompt()
}

// shownSession is the session that the window shows, if there is one.
func (w *Window) shownSession() state.OpenSession {
	if w.chat == nil {
		return state.OpenSession{}
	}
	session := w.chat.session
	return state.OpenSession{Folder: session.Workspace(), ID: session.ID(), Title: session.Title()}
}

// open opens a session in place of the present one. What runs there is stopped only when
// the user agrees.
func (w *Window) open(to target) {
	stop := "Stop and open " + filepath.Base(to.folder)
	if w.chat != nil && recent.Same(to.folder, w.chat.session.Workspace()) {
		stop = "Stop and open the other session"
		if to.session == "" {
			stop = "Stop and start a new session"
		}
	}
	w.stopFirst(stop, func() { w.load(to, nil) })
}

// stopFirst calls do, which leaves the open session. If a goal or a process runs there, it
// asks first: stop is the label of the button that agrees.
func (w *Window) stopFirst(stop string, do func()) {
	if w.chat == nil {
		do()
		return
	}
	folder, processes := w.chat.session.Workspace(), w.processNames()
	title, text := "Stop the running goal?", "muxon still works in "+folder+". Files that it changed stay as they are."
	switch running := w.chat.session.Running(); {
	case !running && processes == "":
		do()
		return
	case !running:
		title, text = "Stop what runs in the background?", "muxon started this in "+folder+", and it ends with the session: "+processes
	case processes != "":
		text += "\n\nThis also stops what runs in the background: " + processes
	}
	w.ask(title, text,
		choice{label: "Keep it running"},
		choice{label: stop, variant: fluidui.Destructive, do: do})
}

// processNames are the processes that run in the open session, or "".
func (w *Window) processNames() string {
	var names []string
	for _, p := range w.chat.session.LiveProcesses() {
		names = append(names, p.Info().Name)
	}
	return strings.Join(names, ", ")
}

// load opens a session and shows it, unless the user chose another one by then. It
// reads files, so most of it does not run on the UI thread. then, which may be nil, runs
// at the end, also when the session can't be opened.
func (w *Window) load(to target, then func()) {
	w.opening++
	number, left := w.opening, w.leaving[to]
	opt := app.OpenOptions{Workspace: to.folder, Version: w.opt.Version, ID: to.session, Connection: w.models.connection()}
	go func() {
		if left != nil {
			<-left
		}
		session, start, err := w.openFolder(opt)
		if err != nil {
			action := "Open the session"
			if to.session == "" {
				action = "Open the project"
			}
			w.report(action, err)
		}
		shown := w.ui.Post(func() {
			switch {
			case err != nil:
			case w.opening != number:
				session.Close()
			default:
				w.present(session, start)
			}
			if then != nil {
				then()
			}
		})
		if !shown && err == nil {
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

// remove deletes a saved session for good when the user agrees. If it is open, a new
// session of its project takes its place. The question also says what that stops.
func (w *Window) remove(from target, title string) {
	text := "“" + title + "”\n\nThe conversation is deleted for good, and changes that muxon made in this session can't be undone any more. " +
		"The files of the project stay as they are."
	agree, do := "Delete", func() { w.retire(from, "Stop and delete", func() { w.erase(from) }) }
	stops := ""
	if w.isOpen(from) {
		if w.chat.session.Running() {
			stops = "\n\nmuxon still works on a goal in this session. Deleting it stops the goal."
		}
		if processes := w.processNames(); processes != "" {
			stops += "\n\nDeleting it stops what runs in the background: " + processes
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
	w.change("Delete the session", on, func(ctx context.Context, workspace, id string) error {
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

// isOpen reports whether the window shows that session.
func (w *Window) isOpen(on target) bool {
	open := w.shownSession()
	return open.Folder == on.folder && open.ID == on.session
}

// retire is [Window.replace], but what runs in from is stopped only when the user agrees,
// with a button that has the label stop.
func (w *Window) retire(from target, stop string, then func()) {
	if !w.isOpen(from) {
		then()
		return
	}
	w.stopFirst(stop, func() { w.replace(from, then) })
}

// replace opens a new session in place of from, if from is the open one, and calls then.
// If no new session can be opened, none is open after that.
func (w *Window) replace(from target, then func()) {
	if !w.isOpen(from) {
		then()
		return
	}
	w.load(target{folder: from.folder}, func() {
		if w.isOpen(from) {
			w.closeChat()
		}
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
	before, done := w.leaving[on], make(chan struct{})
	w.leaving[on] = done
	w.closing.Go(func() {
		if before != nil {
			<-before
		}
		work()
		close(done)
		w.ui.Post(func() {
			if w.leaving[on] == done {
				delete(w.leaving, on)
			}
			w.projects.refresh()
		})
	})
}

// openFolder opens a session and puts its folder first in the list of projects.
func (w *Window) openFolder(opt app.OpenOptions) (*app.Session, app.Start, error) {
	info, err := os.Stat(opt.Workspace)
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("%s is a file, not a folder", opt.Workspace)
	}
	if err != nil {
		return nil, app.Start{}, err
	}
	session, start, err := w.openSession(opt)
	if err != nil {
		return nil, app.Start{}, err
	}
	if err := recent.Add(opt.Workspace); err != nil {
		slog.Error("remember the project", "err", err)
	}
	return session, start, nil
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

// leave closes chat, whose goal may need a moment to stop.
func (w *Window) leave(chat *chatView) {
	w.hold(target{folder: chat.session.Workspace(), session: chat.session.ID()}, chat.close)
}

func (w *Window) reconnect(session *app.Session, provider string) {
	err := session.Reconnect(context.Background(), provider)
	if err != nil {
		slog.Error("connect", "provider", provider, "err", err)
	}
	w.ui.Post(func() {
		if w.chat == nil || w.chat.session != session {
			return
		}
		w.chat.connecting = ""
		w.chat.status.draw()
		if err != nil {
			w.chat.note("Could not connect to "+provider+": "+err.Error(), true)
		}
		w.settings.follow()
	})
}

// askTrust asks whether muxon may work in the workspace of session, and calls then,
// which may be nil, when it may.
func (w *Window) askTrust(session *app.Session, then func()) {
	trusted := func() {
		w.panel.follow(w.chat)
		if w.chat != nil {
			w.chat.design.refresh()
		}
		if then != nil {
			then()
		}
	}
	w.ask("Trust this workspace?", session.Workspace()+"\n\n"+app.TrustNotice,
		choice{label: "Don't trust"},
		choice{label: "This session only", variant: fluidui.Secondary, do: func() {
			session.TrustOnce()
			trusted()
		}},
		choice{label: "Trust", variant: fluidui.Default, do: func() {
			if err := session.Trust(); err != nil {
				w.report("Save the trust, which now holds for this session only", err)
			}
			trusted()
		}})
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
	w.closeQuestion()
	w.questions++
	number := w.questions
	w.asking = number
	answered := func(do func()) {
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
	}, fluidui.Text(breakLong(text, questionWidth)).FontSize(14).Muted().Fluid(), fluidui.FlexRow(buttons...).Gap(8)).ID("ask")))
	w.report("Ask", w.ui.OpenOverlay("ask"))
	w.report("Ask", w.ui.Focus("ask-0"))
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
