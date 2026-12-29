package ui

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/recent"
	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

const (
	// fewSessions is how many sessions of a project are listed at first.
	fewSessions = 5
	// moreSessions is how many more each click on "Show more" lists.
	moreSessions = 20
	// problemColumns is how many characters of a problem fit on a line of the sidebar.
	problemColumns = 30
)

// projectsView lists the projects that the user opened before, each with its sessions.
// Its fields belong to the UI thread.
type projectsView struct {
	w      *Window
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup

	folders []string
	// saved is what was last read, by folder, and problem says why it is not up to
	// date.
	saved   map[string]app.SessionList
	problem string
	// limits is how many sessions to list, for the folders that show more than a few.
	limits map[string]int
	// reading is set while sessions are read, and again when they changed since.
	reading, again bool
	// reveal scrolls to the open session once its project is read.
	reveal bool
	// shown is what is on the screen.
	shown projectsContent
}

// projectsContent is everything that the list of projects shows.
type projectsContent struct {
	projects []state.Project
	problem  string
}

func newProjectsView(w *Window) *projectsView {
	v := &projectsView{w: w, saved: map[string]app.SessionList{}, limits: map[string]int{}}
	v.ctx, v.cancel = context.WithCancel(context.Background())
	return v
}

func (v *projectsView) close() {
	v.cancel()
	v.work.Wait()
}

func (v *projectsView) element() fluidui.Element {
	var rows []fluidui.Element
	if v.shown.problem != "" {
		rows = append(rows, fluidui.Text(v.shown.problem).ID("sessions-problem").FontSize(12).Tone(fluidui.ToneDestructive).Fluid())
	}
	folders := make([]string, len(v.shown.projects))
	for i, project := range v.shown.projects {
		folders[i] = project.Folder
	}
	names := projectNames(folders)
	for i, project := range v.shown.projects {
		rows = append(rows, v.projectRow(i, names[i], project))
		for _, session := range project.Sessions {
			rows = append(rows, v.sessionRow(i, project, session))
		}
		if project.More {
			rows = append(rows, v.moreRow(i, project))
		}
	}
	return fluidui.FlexColumn(rows...).ID("project-list").Fluid().Gap(2).Padding(0, 10, 0, 0)
}

// projectRow is the line of a project: a button that opens it, and what else the user
// can do with it.
func (v *projectsView) projectRow(i int, name string, project state.Project) fluidui.Element {
	folder := project.Folder
	open := fluidui.Button(name).Icon("folder").ID(fmt.Sprintf("project-%d", i)).AccessibleName("Open " + folder).
		Variant(fluidui.Ghost).Grow(1).Basis(fluidui.Px(0)).OnClick(func() { v.w.openProject(folder) })
	open.Widget.LabelStart = true
	return fluidui.FlexRow(open,
		fluidui.Button("").Icon("plus").ID(fmt.Sprintf("new-session-%d", i)).AccessibleName("New session in "+folder).WithTooltip("New session").
			Variant(fluidui.Ghost).Small().OnClick(func() { v.w.newSession(folder) }),
		fluidui.Button("").Icon("x").ID(fmt.Sprintf("forget-%d", i)).AccessibleName("Remove "+folder+" from this list").
			Variant(fluidui.Ghost).Small().OnClick(func() { v.w.forget(folder) }),
	).Align(fluidui.AlignCenter).Gap(2).NoShrink()
}

// sessionRow is the line of a session, under its project: a button that opens it.
func (v *projectsView) sessionRow(i int, project state.Project, session state.Session) fluidui.Element {
	name, hint, variant := "Open the session: "+session.Title, session.Title, fluidui.Ghost
	if session.Open {
		name, variant = "The open session: "+session.Title, fluidui.Secondary
	}
	if !session.Active.IsZero() {
		hint += " · " + session.Active.Local().Format("January 2, 2006, 15:04")
	}
	open := fluidui.Button(session.Title).ID(sessionRowID(i, session.ID)).AccessibleName(name).WithTooltip(hint).
		Variant(variant).Small().Weight(400).Grow(1).Basis(fluidui.Px(0)).OnClick(func() { v.w.openSaved(project.Folder, session.ID) })
	open.Widget.LabelStart = true
	return fluidui.FlexRow(open).Align(fluidui.AlignCenter).Gap(2).NoShrink().Padding(0, 0, 0, 24)
}

func sessionRowID(project int, session string) string {
	return fmt.Sprintf("session-%d-%s", project, session)
}

// moreRow is the button after the sessions of a project that has more of them.
func (v *projectsView) moreRow(i int, project state.Project) fluidui.Element {
	more := fluidui.Button("Show more").ID(fmt.Sprintf("more-sessions-%d", i)).AccessibleName("Show more sessions of " + project.Folder).
		Variant(fluidui.Ghost).Tone(fluidui.ToneMuted).Small().Grow(1).Basis(fluidui.Px(0)).OnClick(func() {
		v.limits[project.Folder] = v.limit(project.Folder) + moreSessions
		v.read()
	})
	more.Widget.LabelStart = true
	return fluidui.FlexRow(more).NoShrink().Padding(0, 0, 0, 24)
}

func (v *projectsView) limit(folder string) int { return max(fewSessions, v.limits[folder]) }

// refresh shows the projects as they are now, and their sessions once they are read.
// Don't call it from a click on the list, because it removes the widgets there.
func (v *projectsView) refresh() {
	folders, err := recent.Projects()
	if err != nil {
		slog.Error("read the recent projects", "err", err)
	}
	v.folders = folders
	v.draw()
	v.read()
}

// follow keeps the list up to date with the open session. A session is saved before its
// goal reports the start, and its end is saved before the goal reports that.
func (v *projectsView) follow(ev app.Event) {
	switch ev := ev.(type) {
	case app.GoalFinished:
		v.refresh()
	case app.EngineEvent:
		if ev.Type == "session.start" {
			v.refresh()
		}
	}
}

// read reads the sessions of all projects away from the UI thread and shows them. The
// CLI adds sessions too, so what was read before may be old.
func (v *projectsView) read() {
	v.again = v.reading
	if v.reading || v.ctx.Err() != nil {
		return
	}
	v.reading = true
	open := v.w.shownSession()
	filters := make([]app.SessionFilter, len(v.folders))
	for i, folder := range v.folders {
		filters[i] = app.SessionFilter{Workspace: folder, Limit: v.limit(folder)}
		if folder == open.Folder {
			filters[i].Include = open.ID
		}
	}
	v.work.Go(func() {
		saved, err := listSessions(v.ctx, filters)
		v.w.ui.Post(func() {
			v.reading = false
			if v.ctx.Err() != nil {
				return
			}
			v.show(saved, err)
			if v.again {
				v.read()
			}
		})
	})
}

func listSessions(ctx context.Context, filters []app.SessionFilter) (map[string]app.SessionList, error) {
	saved := map[string]app.SessionList{}
	for _, filter := range filters {
		list, err := app.Sessions(ctx, filter)
		if err != nil {
			return nil, err
		}
		saved[filter.Workspace] = list
	}
	return saved, nil
}

// show shows the sessions that were read. After an error it keeps the earlier ones.
func (v *projectsView) show(saved map[string]app.SessionList, err error) {
	if err == nil {
		v.saved, v.problem = saved, ""
	} else if problem := "The saved sessions can't be read: " + err.Error(); problem != v.problem {
		slog.Error("list the sessions", "err", err)
		v.problem = problem
	}
	v.draw()
	if v.reveal && !v.again {
		v.reveal = false
		v.w.ui.Post(v.revealOpen)
	}
}

// draw makes the list again if it changed. The focus stays where it is.
func (v *projectsView) draw() {
	next := projectsContent{projects: state.Projects(v.folders, v.saved, v.w.shownSession()), problem: breakLong(v.problem, problemColumns)}
	if reflect.DeepEqual(next, v.shown) {
		return
	}
	v.shown = next
	ui := v.w.ui
	focused := ui.Focused()
	v.w.report("Show the projects", ui.RemoveTree("project-list"))
	v.w.report("Show the projects", ui.AddChildTree("projects", v.element()))
	forgetRemoved(ui)
	if _, ok := ui.Lookup(focused); ok && focused != ui.Focused() {
		v.w.report("Focus", ui.Focus(focused))
	}
}

// revealOpen scrolls to the open session.
func (v *projectsView) revealOpen() {
	for i, project := range v.shown.projects {
		for _, session := range project.Sessions {
			if session.Open {
				v.w.ui.Reveal(sessionRowID(i, session.ID))
			}
		}
	}
}
