package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/recent"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

// projectList shows the projects that the user opened before.
func (w *Window) projectList() fluidui.Element {
	folders, err := recent.Projects()
	if err != nil {
		slog.Error("read the recent projects", "err", err)
	}
	var rows []fluidui.Element
	for i, name := range projectNames(folders) {
		folder, variant := folders[i], fluidui.Ghost
		if w.chat != nil && w.chat.session.Workspace() == folder {
			variant = fluidui.Secondary
		}
		open := fluidui.Button(name).Icon("folder").ID(fmt.Sprintf("project-%d", i)).AccessibleName("Open " + folder).
			Variant(variant).Grow(1).Basis(fluidui.Px(0)).OnClick(func() { w.openProject(folder) })
		open.Widget.LabelStart = true
		rows = append(rows, fluidui.FlexRow(open,
			fluidui.Button("").Icon("x").ID(fmt.Sprintf("forget-%d", i)).AccessibleName("Remove "+folder+" from this list").
				Variant(fluidui.Ghost).Small().OnClick(func() { w.forget(folder) }),
		).Align(fluidui.AlignCenter).Gap(2))
	}
	return fluidui.FlexColumn(rows...).ID("project-list").Fluid().Gap(4).Padding(0, 10, 0, 0)
}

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

func (w *Window) refreshProjects() {
	w.report("Show the projects", w.ui.RemoveTree("project-list"))
	w.report("Show the projects", w.ui.AddChildTree("projects", w.projectList()))
	forgetRemoved(w.ui)
}

func (w *Window) forget(folder string) {
	w.report("Remove the project from the list", recent.Remove(folder))
	w.ui.Post(w.refreshProjects)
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

func (w *Window) dropped(paths []string) error {
	if len(paths) != 1 {
		return errors.New("drop one folder at a time")
	}
	w.ui.Post(func() { w.openProject(paths[0]) })
	return nil
}

// openProject starts a session in folder. A goal that runs is stopped only when the
// user agrees.
func (w *Window) openProject(folder string) {
	if w.chat == nil {
		go w.load(folder)
		return
	}
	current := w.chat.session
	switch {
	case recent.Same(folder, current.Workspace()):
		w.settings.hide()
		w.report("Focus", w.chat.prompt.Focus())
	case current.Running():
		w.ask("Stop the running goal?", "muxon still works in "+current.Workspace()+". Files that it changed stay as they are.",
			choice{label: "Keep it running"},
			choice{label: "Stop and open " + filepath.Base(folder), variant: fluidui.Destructive, do: func() { go w.load(folder) }})
	default:
		go w.load(folder)
	}
}

// load opens a session in folder and shows it. It reads files, so it does not run on
// the UI thread.
func (w *Window) load(folder string) {
	info, err := os.Stat(folder)
	if err == nil && !info.IsDir() {
		err = fmt.Errorf("%s is a file, not a folder", folder)
	}
	if err != nil {
		w.report("Open the project", err)
		return
	}
	session, start, err := w.openSession(folder, w.opt.Version)
	if err != nil {
		w.report("Open the project", err)
		return
	}
	if err := recent.Add(folder); err != nil {
		slog.Error("remember the project", "err", err)
	}
	shown := w.ui.Post(func() {
		w.show(session)
		w.refreshProjects()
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
	})
	if !shown {
		session.Close()
	}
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
	})
}

// askTrust asks whether muxon may work in the workspace of session, and calls then,
// which may be nil, when it may.
func (w *Window) askTrust(session *app.Session, then func()) {
	trusted := func() {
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
