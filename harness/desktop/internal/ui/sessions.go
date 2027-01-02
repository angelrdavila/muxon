package ui

import (
	"context"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	// fewSessions is how many sessions of a project are listed at first.
	fewSessions = 5
	// moreSessions is how many more each click on "Show more" lists.
	moreSessions = 20
	// problemColumns is how many characters of a problem fit on a line of the sidebar.
	problemColumns = 30
	// sessionIndent and archivedIndent put sessions under their project, and archived
	// ones a little further in, under their button.
	sessionIndent, archivedIndent = 24.0, 36.0
	// rowGap is between the parts of a row, menuWidth is the width of its menu button,
	// and dotWidth that of the dot that shows an activity.
	rowGap, menuWidth, dotWidth = 2.0, 36.0, 8.0
	// hintWidth is where a long hint wraps.
	hintWidth = 360.0
	// projectDragType marks a project that is dragged to another place in the list.
	projectDragType = "project"
	// noProjectRow is the number that the chats without a project have in the IDs of the list,
	// where the projects count from 0.
	noProjectRow = -1
)

// besideRow puts the hint of a button to the right of its row, so that it covers no other
// row and the pointer can move up and down the list. after has the widths of what follows
// the button in the row.
func besideRow(after ...float64) fluidui.TooltipOptions {
	offset := 0.0
	for _, width := range after {
		offset += rowGap + width
	}
	return fluidui.TooltipOptions{Side: fluidui.TooltipRight, SideOffset: offset, CollisionPadding: 8, MaxWidth: hintWidth, DisableHoverableContent: true}
}

// projectsView lists the projects that the user opened before, each with its sessions.
// Its fields belong to the UI thread.
type projectsView struct {
	w      *Window
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup

	// chats stands for the chats without a project, which are always in the list. It is empty
	// if muxon can't have any.
	chats string
	// collapsed holds those of folders whose sessions are hidden, and chats if its are.
	folders, collapsed []string
	// repositories holds those of folders in which a session can have a worktree.
	repositories []string
	// saved is what was last read, by folder, and problem says why it is not up to
	// date.
	saved   map[string]state.Saved
	problem string
	// limits is how many sessions to list, for the folders that show more than a few.
	// archiveLimits is the same for archived sessions.
	limits, archiveLimits map[string]int
	// expanded has the folders whose archived sessions are listed.
	expanded map[string]bool
	// reading is set while sessions are read, and again when they changed since.
	reading, again bool
	// looking has the folders at which [projectsView.look] looks, and learned what was shown of
	// each folder last. waits is set while another look at those out of reach is due, which is
	// after recheck.
	looking map[string]bool
	learned map[string]string
	waits   bool
	recheck time.Duration
	// reveal scrolls to the open session once its project is read.
	reveal bool
	// making has a project for each worktree that is being made.
	making []string
	// menu is the one of the list that was opened last.
	menu string
	// shown is what is on the screen.
	shown projectsContent
}

// projectsContent is everything that the list of projects shows.
type projectsContent struct {
	// incognito has the open incognito chats.
	incognito []state.LiveSession
	// chats has the chats without a project. Its folder is empty if there can't be any.
	chats                state.Project
	projects             []state.Project
	repositories, making []string
	problem              string
	// notes are those of [folderNote], by folder.
	notes map[string]string
}

func newProjectsView(w *Window) *projectsView {
	v := &projectsView{w: w, saved: map[string]state.Saved{}, limits: map[string]int{}, archiveLimits: map[string]int{}, expanded: map[string]bool{}, looking: map[string]bool{}, recheck: lookAgain}
	v.ctx, v.cancel = context.WithCancel(context.Background())
	return v
}

func (v *projectsView) close() {
	v.cancel()
	v.work.Wait()
}

func (v *projectsView) element() fluidui.Element {
	rows := v.incognitoRows()
	if len(v.shown.projects) > 0 {
		rows = append(rows, v.collapseAllRow())
	}
	if v.shown.problem != "" {
		rows = append(rows, fluidui.Text(v.shown.problem).ID("sessions-problem").FontSize(12).Tone(fluidui.ToneDestructive).Fluid())
	}
	folders := make([]string, len(v.shown.projects))
	for i, project := range v.shown.projects {
		folders[i] = project.Folder
	}
	names := projectNames(folders)
	if v.shown.chats.Folder != "" {
		rows = append(rows, v.rowsOf(noProjectRow, v.chatsRow(v.shown.chats), v.shown.chats)...)
	}
	for i, project := range v.shown.projects {
		rows = append(rows, v.rowsOf(i, v.projectRow(i, names[i], project), project)...)
	}
	return fluidui.FlexColumn(rows...).ID("project-list").Fluid().Gap(2).Padding(0, 10, 0, 0)
}

// rowsOf are the lines of a project: head, and its sessions below.
func (v *projectsView) rowsOf(i int, head fluidui.Element, project state.Project) []fluidui.Element {
	rows := []fluidui.Element{head}
	if note := v.shown.notes[project.Folder]; note != "" {
		rows = append(rows, folderRow(i, note))
	}
	if slices.Contains(v.shown.making, project.Folder) {
		rows = append(rows, fluidui.Text("Making a worktree…").ID(fmt.Sprintf("making-%d", i)).FontSize(13).Muted().Fluid().Padding(4, 0, 4, 34))
	}
	for _, session := range project.Sessions {
		rows = append(rows, v.sessionRow(i, project, session))
	}
	if note := v.sessionsNote(project); note != "" {
		rows = append(rows, fluidui.Text(note).ID(fmt.Sprintf("sessions-note-%d", i)).FontSize(13).Muted().Fluid().Padding(4, 0, 4, 34))
	}
	if project.More {
		rows = append(rows, v.moreRow(fmt.Sprintf("more-sessions-%d", i), "Show more sessions of "+spoken(project.Folder), sessionIndent, v.limits, project.Folder))
	}
	return append(rows, v.archiveRows(i, project)...)
}

// sessionsNote says why no saved sessions are listed under a project that is not
// collapsed, unless the problem above the list says so. The chats without a project need no
// reason, because their entry is there before the first one. That a folder can't be reached is
// reason enough.
func (v *projectsView) sessionsNote(project state.Project) string {
	switch {
	case project.Collapsed || v.shown.problem != "" || project.Folder == v.shown.chats.Folder || v.shown.notes[project.Folder] != "":
		return ""
	case project.Unread:
		return "Reading the sessions…"
	case len(project.Sessions) == 0 && project.Archive.Count == 0:
		return "No sessions yet"
	default:
		return ""
	}
}

// collapseAllRow is the bar above the projects that hides or shows the sessions of
// every project at once.
func (v *projectsView) collapseAllRow() fluidui.Element {
	all := true
	for _, project := range v.shown.all() {
		if !project.Collapsed {
			all = false
			break
		}
	}
	icon, label, hint := "chevrons-down-up", "Collapse all", "Hide the sessions of every project"
	if all {
		icon, label, hint = "chevrons-up-down", "Show all", "Show the sessions of every project"
	}
	bar := fluidui.Button(label).Icon(icon).ID("collapse-all").AccessibleName(hint).WithTooltip(hint).
		Variant(fluidui.Ghost).Small().Grow(1).Basis(fluidui.Px(0)).OnClick(func() { v.setCollapsedAll(!all) })
	bar.Widget.LabelStart = true
	return fluidui.FlexRow(bar).NoShrink().Gap(rowGap)
}

// collapseButton is the arrow that hides the sessions of a project, or shows them again.
func (v *projectsView) collapseButton(i int, project state.Project) fluidui.Element {
	icon, hint, now := "chevron-down", "Hide the sessions", "expanded"
	if project.Collapsed {
		icon, hint, now = "chevron-right", "Show the sessions", "collapsed"
	}
	return fluidui.Button("").Icon(icon).ID(fmt.Sprintf("collapse-%d", i)).AccessibleName(hint + " of " + spoken(project.Folder) + ", now " + now).WithTooltip(hint).
		Variant(fluidui.Ghost).Small().Width(fluidui.Px(24)).NoShrink().OnClick(func() { v.setCollapsed(project.Folder, !project.Collapsed) })
}

// spoken names a project for a screen reader.
func spoken(folder string) string {
	if app.KnownNoProject(folder) {
		return "the chats without a project"
	}
	return folder
}

// chatsRow is the line above the chats without a project. Unlike that of a project, it has a
// fixed place at the top of the list and can't be removed.
func (v *projectsView) chatsRow(chats state.Project) fluidui.Element {
	folder := chats.Folder
	action, variant := "Chat without a project", fluidui.Ghost
	if chats.HidesOpen {
		action, variant = action+", which has the open session", fluidui.Secondary
	}
	look, active := activityLooks[chats.Hidden]
	if active {
		action += ", where a session " + look.says
	}
	open := fluidui.Button(app.NoProject).Icon("message-circle").ID("no-project").AccessibleName(action).
		WithTooltip("Chat and get things done without a project folder").WithTooltipOptions(besideRow(menuWidth)).
		Variant(variant).Grow(1).Basis(fluidui.Px(0)).OnClick(func() { v.w.openProject(folder) })
	open.Widget.LabelStart = true
	parts := []fluidui.Element{v.collapseButton(noProjectRow, chats), open}
	if active {
		parts = append(parts, look.dot("no-project-activity"))
	}
	return fluidui.FlexRow(append(parts,
		fluidui.Button("").Icon("plus").ID("new-chat").AccessibleName("New chat without a project").
			WithTooltip("New chat").WithTooltipOptions(besideRow()).Variant(fluidui.Ghost).Small().OnClick(func() { v.w.newSession(folder) }),
	)...).ID("no-project-row").Align(fluidui.AlignCenter).Gap(rowGap).NoShrink()
}

// projectRow is the line of a project: a button that opens it, and what else the user
// can do with it. The button is marked while it hides the open session. The row takes
// another project dropped on it, which moves that project to its place.
func (v *projectsView) projectRow(i int, name string, project state.Project) fluidui.Element {
	folder := project.Folder
	rowID := fmt.Sprintf("project-row-%d", i)
	action, variant := "Open "+folder, fluidui.Ghost
	if project.HidesOpen {
		action, variant = action+", which has the open session", fluidui.Secondary
	}
	open := fluidui.Button(name).ID(fmt.Sprintf("project-%d", i)).AccessibleName(action).
		Variant(variant).Grow(1).Basis(fluidui.Px(0)).OnClick(func() { v.w.openProject(folder) })
	open.Widget.LabelStart = true
	parts := []fluidui.Element{v.dragHandle(i, folder, rowID), v.collapseButton(i, project), open}
	if look, ok := activityLooks[project.Hidden]; ok {
		open = open.AccessibleName(action + ", where a session " + look.says)
		parts[2] = open
		parts = append(parts, look.dot(fmt.Sprintf("activity-%d", i)))
	}
	var actions []sessionAction
	if slices.Contains(v.shown.repositories, folder) {
		actions = append(actions, sessionAction{
			fluidui.SelectOption{Value: "worktree", Label: "New session in a worktree", Icons: fluidui.IconSlots{Leading: lucide.GitBranchPlus}},
			func(on target) { v.w.newInWorktree(on.folder) },
		})
	}
	actions = append(actions, sessionAction{
		fluidui.SelectOption{Value: "forget", Label: "Remove from this list", Icons: fluidui.IconSlots{Leading: lucide.X}},
		func(on target) { v.w.forget(on.folder) },
	})
	row := fluidui.FlexRow(append(parts,
		fluidui.Button("").Icon("plus").ID(fmt.Sprintf("new-session-%d", i)).AccessibleName("New session in "+folder).
			WithTooltip("New session").WithTooltipOptions(besideRow(menuWidth)).Variant(fluidui.Ghost).Small().OnClick(func() { v.w.newSession(folder) }),
		v.keepOpen(fmt.Sprintf("project-menu-%d", i), fluidui.NewDropdownMenu("", menuOf(actions, target{folder: folder}))).AccessibleName("Actions for the project "+folder).
			WithTooltip("Actions").WithTooltipOptions(besideRow()).Icon("ellipsis").Variant(fluidui.Ghost).Width(fluidui.Px(menuWidth)).NoShrink(),
	)...).ID(rowID).Align(fluidui.AlignCenter).Gap(rowGap).NoShrink()
	row.Widget.DropTypes = []string{projectDragType}
	row.Widget.CanDrop = func(d fluidui.DragEvent) bool {
		_, other := draggedProject(d, folder)
		return other
	}
	row.Widget.OnEvent = func(e fluidui.Event) {
		if from, ok := droppedProject(e, folder); ok {
			v.moveProject(from, i)
		}
	}
	return row
}

// draggedProject is the folder of the project in a drag of the list, when it is not
// the project in folder itself.
func draggedProject(d fluidui.DragEvent, folder string) (string, bool) {
	from, ok := d.Data.(string)
	if !ok || d.DataType != projectDragType || recent.Same(from, folder) {
		return "", false
	}
	return from, true
}

// droppedProject is the project that a drop event left on the row of the project in
// folder.
func droppedProject(e fluidui.Event, folder string) (string, bool) {
	d, ok := e.Value.(fluidui.DragEvent)
	if e.Type != fluidui.Drop || !ok {
		return "", false
	}
	return draggedProject(d, folder)
}

// dragHandle is the grip that moves the project of a row up or down the list.
func (v *projectsView) dragHandle(i int, folder, rowID string) fluidui.Element {
	handle := fluidui.Button("").ID(fmt.Sprintf("project-handle-%d", i)).AccessibleName("Move " + folder).
		WithTooltip("Drag to reorder").Variant(fluidui.Ghost).Small().Width(fluidui.Px(24)).NoShrink()
	handle.Widget.Icons = fluidui.IconSlots{Leading: lucide.GripVertical}
	handle.Widget.Draggable = true
	handle.Widget.DragType = projectDragType
	handle.Widget.DragData = folder
	handle.Widget.DragPicture = rowID
	handle.Widget.DragWithin = "projects"
	return handle
}

// moveProject puts the project in folder where the project at index to is, and shows
// the list in the new order.
func (v *projectsView) moveProject(folder string, to int) {
	v.w.report("Move the project", recent.Move(folder, to))
	v.w.ui.Post(v.refresh)
}

// sessionRow is the line of a session, under its project: a button that opens it, and
// its menu.
func (v *projectsView) sessionRow(i int, project state.Project, session state.Session) fluidui.Element {
	kind, hint, variant, indent := "session", session.Title, fluidui.Ghost, sessionIndent
	if session.Archived {
		kind, indent = "archived session", archivedIndent
	}
	name := "Open the " + kind + ": " + session.Title
	if session.Open {
		name, variant = "The open "+kind+": "+session.Title, fluidui.Secondary
	}
	look, active := activityLooks[session.Activity]
	weight := 400
	if session.Activity == state.WaitsForUser {
		weight = 600
	}
	if active {
		name += ", which " + look.says
		hint += " · " + look.says
	}
	if session.Branch != "" {
		name += ", in a worktree on the branch " + session.Branch
		hint += " · on the branch " + session.Branch + " in " + session.Worktree
	}
	if !session.Active.IsZero() {
		hint += " · " + session.Active.Local().Format("January 2, 2006, 15:04")
	}
	on := target{folder: project.Folder, session: session.ID}
	click := func() { v.w.openSaved(on.folder, on.session) }
	if session.Deleted {
		name, click = "Delete the rest of the "+kind+": "+session.Title, func() { v.w.erase(on) }
	}
	actions := v.sessionActions(session)
	var after []float64
	if active {
		after = append(after, dotWidth)
	}
	if len(actions) > 0 {
		after = append(after, menuWidth)
	}
	open := fluidui.Button(session.Title).ID(sessionRowID(i, session.ID)).AccessibleName(name).WithTooltip(hint).WithTooltipOptions(besideRow(after...)).
		Variant(variant).Small().Weight(weight).Grow(1).Basis(fluidui.Px(0)).OnClick(click)
	open.Widget.LabelStart = true
	if session.Branch != "" {
		open = open.Icon("git-branch")
	}
	row := fluidui.FlexRow(open)
	if active {
		row = row.WithChildren(look.dot(fmt.Sprintf("session-activity-%d-%s", i, session.ID)))
	}
	row = row.Align(fluidui.AlignCenter).Gap(rowGap).NoShrink().Padding(0, 0, 0, indent)
	if len(actions) == 0 {
		return row
	}
	menu := menuOf(actions, on)
	button := v.keepOpen(sessionMenuID(i, session.ID), fluidui.NewDropdownMenu("", menu)).AccessibleName("Actions for the " + kind + ": " + session.Title).
		WithTooltip("Actions").WithTooltipOptions(besideRow()).Icon("ellipsis").Variant(fluidui.Ghost).Width(fluidui.Px(menuWidth)).NoShrink()
	area := fmt.Sprintf("session-area-%d-%s", i, session.ID)
	return v.keepOpen(area, actionArea(area, menu, row.Fluid().WithChildren(button)))
}

// keepOpen gives a menu its id, and makes [projectsView.draw] wait while it is open, because
// that would close it.
func (v *projectsView) keepOpen(id string, menu fluidui.Element) fluidui.Element {
	return menu.ID(id).OnOpenChange(func(open bool) {
		if open {
			v.menu = id
			return
		}
		v.w.ui.Post(v.draw)
	})
}

// actionArea opens menu on a right click on content, and on the menu key while the focus
// is in it. It has no tab stop of its own. Without a role, FluidUI hides the entries of
// the menu from screen readers.
func actionArea(id string, menu fluidui.ContextMenuProps, content fluidui.Element) fluidui.Element {
	area := fluidui.NewContextMenu(menu, content).ID(id).WithTabStop(func() bool { return false }).NoShrink()
	area.Widget.Accessibility = &fluidui.AccessibilityOptions{Role: fluidui.AccessibilityGroup}
	return area
}

// activityLook is how the list shows what a session does.
type activityLook struct {
	tone fluidui.Tone
	// says completes a sentence that starts with the session.
	says string
}

// activityLooks has no entry for [state.Idle].
var activityLooks = map[state.Activity]activityLook{
	state.HasProcesses: {fluidui.ToneMuted, "has a program running in the background"},
	state.Works:        {fluidui.ToneInfo, "is working"},
	state.HasEnded:     {fluidui.ToneSuccess, "has ended a goal that you have not seen"},
	state.WaitsForUser: {fluidui.ToneWarning, "waits for you"},
}

// dot does not pulse, because a moving one makes the window draw all the time.
func (l activityLook) dot(id string) fluidui.Element {
	return fluidui.NewStatusDot(fluidui.StatusDotProps{Tone: l.tone, Label: "This session " + l.says}).ID(id)
}

func sessionRowID(project int, session string) string {
	return fmt.Sprintf("session-%d-%s", project, session)
}

func sessionMenuID(project int, session string) string {
	return fmt.Sprintf("session-menu-%d-%s", project, session)
}

// sessionAction is an entry in the menu of a session.
type sessionAction struct {
	fluidui.SelectOption
	do func(target)
}

// sessionActions are the entries in the menu of a session. One that is not saved yet has
// only those about its worktree.
func (v *projectsView) sessionActions(session state.Session) []sessionAction {
	if session.Branch == "" {
		return v.savedActions(session)
	}
	return append([]sessionAction{
		{fluidui.SelectOption{Value: "branch", Label: "Copy the branch name", Icons: fluidui.IconSlots{Leading: lucide.GitBranch}}, func(target) { v.w.copy(session.Branch) }},
		{fluidui.SelectOption{Value: "folder", Label: "Copy the worktree folder", Icons: fluidui.IconSlots{Leading: lucide.Copy}}, func(target) { v.w.copy(session.Worktree) }},
	}, v.savedActions(session)...)
}

// savedActions are the entries that a session has once it is saved.
func (v *projectsView) savedActions(session state.Session) []sessionAction {
	remove := sessionAction{
		fluidui.SelectOption{Value: "delete", Label: "Delete…", Icons: fluidui.IconSlots{Leading: lucide.Trash}, Variant: fluidui.Destructive},
		func(on target) { v.w.remove(on, session) },
	}
	switch {
	case session.Active.IsZero():
		return nil
	case session.Deleted:
		remove.Label, remove.do = "Delete the rest", v.w.erase
		return []sessionAction{remove}
	case session.Archived:
		return []sessionAction{{fluidui.SelectOption{Value: "restore", Label: "Restore", Icons: fluidui.IconSlots{Leading: lucide.ArchiveRestore}}, v.w.restore}, remove}
	default:
		return []sessionAction{{fluidui.SelectOption{Value: "archive", Label: "Archive", Icons: fluidui.IconSlots{Leading: lucide.Archive}}, v.w.archive}, remove}
	}
}

// menuOf is a menu that runs actions on a session.
func menuOf(actions []sessionAction, on target) fluidui.DropdownMenuProps {
	menu := fluidui.DropdownMenuProps{OnAction: func(value string) {
		for _, action := range actions {
			if action.Value == value {
				action.do(on)
			}
		}
	}}
	for _, action := range actions {
		menu.Options = append(menu.Options, action.SelectOption)
	}
	return menu
}

// archiveRows are the lines after the sessions of a project that has archived ones: a
// button that lists them, and those that are listed.
func (v *projectsView) archiveRows(i int, project state.Project) []fluidui.Element {
	archive := project.Archive
	if archive.Count == 0 {
		return nil
	}
	icon, hint, now := "chevron-right", "Show", "collapsed"
	if archive.Expanded {
		icon, hint, now = "chevron-down", "Hide", "expanded"
	}
	name := fmt.Sprintf("%s the archived sessions of %s, %d in all, now %s", hint, spoken(project.Folder), archive.Count, now)
	toggle := fluidui.Button(fmt.Sprintf("Archived (%d)", archive.Count)).Icon(icon).ID(fmt.Sprintf("archive-%d", i)).AccessibleName(name).
		Variant(fluidui.Ghost).Small().Grow(1).Basis(fluidui.Px(0)).OnClick(func() { v.expandArchive(project.Folder, !archive.Expanded) })
	toggle.Widget.LabelStart = true
	rows := []fluidui.Element{fluidui.FlexRow(toggle).NoShrink().Padding(0, 0, 0, sessionIndent)}
	for _, session := range archive.Sessions {
		rows = append(rows, v.sessionRow(i, project, session))
	}
	if archive.More {
		rows = append(rows, v.moreRow(fmt.Sprintf("more-archived-%d", i), "Show more archived sessions of "+spoken(project.Folder), archivedIndent, v.archiveLimits, project.Folder))
	}
	return rows
}

// expandArchive lists the archived sessions of a project, or hides them again.
func (v *projectsView) expandArchive(folder string, expand bool) {
	v.expanded[folder] = expand
	v.w.ui.Post(func() {
		v.draw()
		v.read()
	})
}

// moreRow is the button after a list of sessions that is not complete. limits is how
// many each folder lists.
func (v *projectsView) moreRow(id, name string, indent float64, limits map[string]int, folder string) fluidui.Element {
	more := fluidui.Button("Show more").ID(id).AccessibleName(name).
		Variant(fluidui.Ghost).Tone(fluidui.ToneMuted).Small().Grow(1).Basis(fluidui.Px(0)).OnClick(func() {
		limits[folder] = limit(limits, folder) + moreSessions
		v.read()
	})
	more.Widget.LabelStart = true
	return fluidui.FlexRow(more).NoShrink().Padding(0, 0, 0, indent)
}

func limit(limits map[string]int, folder string) int { return max(fewSessions, limits[folder]) }

// setCollapsed hides the sessions of the project in folder, or shows them again.
func (v *projectsView) setCollapsed(folder string, collapsed bool) {
	v.w.report("Remember which projects are collapsed", recent.SetCollapsed(folder, collapsed))
	v.w.ui.Post(v.refresh)
}

// setCollapsedAll hides the sessions of every project, or shows them again.
func (v *projectsView) setCollapsedAll(collapsed bool) {
	v.w.report("Remember which projects are collapsed", recent.SetCollapsedAll(collapsed))
	v.w.ui.Post(v.refresh)
}

// expandOpen shows the open session in the list if its project is collapsed.
func (v *projectsView) expandOpen() {
	open := v.w.chat.session.Project()
	if slices.ContainsFunc(v.collapsed, func(folder string) bool { return recent.Same(folder, open) }) {
		v.reveal = true
		v.setCollapsed(open, false)
	}
}

// allFolders is where the sessions in the list belong: to no project, or to one of folders.
func (v *projectsView) allFolders() []string {
	if v.chats == "" {
		return v.folders
	}
	return append([]string{v.chats}, v.folders...)
}

// all is everything that has sessions.
func (c projectsContent) all() []state.Project {
	if c.chats.Folder == "" {
		return c.projects
	}
	return append([]state.Project{c.chats}, c.projects...)
}

// numberOf is what the project at index at of [projectsContent.all] has in the IDs of the list.
func (c projectsContent) numberOf(at int) int {
	if c.chats.Folder == "" {
		return at
	}
	return at - 1
}

// incognito returns the open incognito chats. They are in no project.
func (v *projectsView) incognito() []state.LiveSession {
	var out []state.LiveSession
	for _, l := range v.w.incognito() {
		out = append(out, state.LiveSession{Folder: l.session.Project(), ID: l.session.ID(), Title: l.session.Title(), Open: l.view() != nil, Activity: l.activity()})
	}
	return out
}

// live returns the sessions that are open, each under the folder of its project in the list.
func (v *projectsView) live() []state.LiveSession {
	var out []state.LiveSession
	for _, l := range v.w.live {
		folder := l.session.Project()
		if at := slices.IndexFunc(v.folders, func(other string) bool { return recent.Same(folder, other) }); at >= 0 {
			folder = v.folders[at]
		}
		live := state.LiveSession{Folder: folder, ID: l.session.ID(), Title: l.session.Title(), Open: l.view() != nil, Activity: l.activity()}
		if at := l.session.Worktree(); at != nil {
			live.Worktree, live.Branch = at.Folder, at.Branch
		}
		out = append(out, live)
	}
	return out
}

// refresh shows the projects as they are now, and their sessions once they are read. A
// project with a session in the background is listed even if the user opened many others since.
// Don't call it from a click on the list, because it removes the widgets there.
func (v *projectsView) refresh() {
	v.list()
	v.look(v.used()...)
}

// list is refresh with what muxon remembers of the folders.
func (v *projectsView) list() {
	folders, err := recent.Projects()
	if err != nil {
		slog.Error("read the recent projects", "err", err)
	}
	collapsed, err := recent.Collapsed()
	if err != nil {
		slog.Error("read which projects are collapsed", "err", err)
	}
	for _, l := range v.w.live {
		folder := l.session.Project()
		if l.view() == nil && !l.session.NoProject() && !slices.ContainsFunc(folders, func(other string) bool { return recent.Same(folder, other) }) {
			folders = append(folders, folder)
		}
	}
	if v.chats, err = app.NoProjectFolder(); err != nil {
		slog.Error("find the chats without a project", "err", err)
	}
	v.folders, v.collapsed = folders, collapsed
	v.repositories = slices.DeleteFunc(slices.Clone(folders), func(folder string) bool { return !app.CouldHaveWorktree(folder) })
	v.draw()
	v.read()
}

// follow keeps the list up to date with the live sessions. A session is saved before its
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

// read reads the sessions of the projects that are not collapsed away from the UI thread
// and shows them. The CLI adds sessions too, so what was read before may be old, and
// nothing is kept of the collapsed ones. It always reads those of a project with a live
// session, also the archived ones, because that session may be one of them.
func (v *projectsView) read() {
	v.again = v.reading
	if v.reading || v.ctx.Err() != nil {
		return
	}
	v.reading = true
	live := map[string][]string{}
	for _, session := range v.live() {
		live[session.Folder] = append(live[session.Folder], session.ID)
	}
	var filters []app.SessionFilter
	for _, folder := range v.allFolders() {
		isLive := len(live[folder]) > 0
		if slices.Contains(v.collapsed, folder) && !isLive {
			continue
		}
		if folder != v.chats && !canRead(folder) {
			continue
		}
		active := app.SessionFilter{Workspace: folder, Limit: limit(v.limits, folder), Remembered: true}
		archived := app.SessionFilter{Workspace: folder, Limit: limit(v.archiveLimits, folder), Archived: true, Remembered: true}
		active.Include, archived.Include = live[folder], live[folder]
		filters = append(filters, active)
		if v.expanded[folder] || isLive {
			filters = append(filters, archived)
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

func listSessions(ctx context.Context, filters []app.SessionFilter) (map[string]state.Saved, error) {
	saved := map[string]state.Saved{}
	for _, filter := range filters {
		list, err := app.Sessions(ctx, filter)
		if err != nil {
			return nil, err
		}
		read := saved[filter.Workspace]
		if filter.Archived {
			read.Archived = list
		} else {
			read.Active = list
		}
		saved[filter.Workspace] = read
	}
	return saved, nil
}

// show shows the sessions that were read. After an error it keeps the earlier ones.
func (v *projectsView) show(saved map[string]state.Saved, err error) {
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

// draw makes the list again if it changed. The focus stays where it is, or goes to the
// next session if its session has left the list. While a menu of the list is open, the change
// waits until it closes.
func (v *projectsView) draw() {
	live := v.live()
	for _, open := range live {
		if saved, ok := v.saved[open.Folder]; ok && open.Open {
			v.w.chat.archived.Set(slices.ContainsFunc(saved.Archived.Sessions, func(s app.SessionInfo) bool { return s.ID == open.ID }))
		}
	}
	projects, chats := state.Projects(v.allFolders(), v.collapsed, v.saved, v.expanded, live), state.Project{}
	if v.chats != "" {
		chats, projects = projects[0], projects[1:]
	}
	next := projectsContent{
		incognito: v.incognito(), chats: chats, projects: projects, repositories: v.repositories,
		making: slices.Clone(v.making), problem: breakLong(v.problem, problemColumns), notes: v.folderNotes(),
	}
	if reflect.DeepEqual(next, v.shown) || v.w.ui.SelectOpen(v.menu) {
		return
	}
	before := v.shown
	v.shown = next
	ui := v.w.ui
	focused := ui.Focused()
	v.w.report("Show the projects", ui.RemoveTree("project-list"))
	v.w.report("Show the projects", ui.AddChildTree("projects", v.element()))
	forgetRemoved(ui)
	if _, ok := ui.Lookup(focused); !ok {
		focused = v.neighbor(before, focused)
	}
	if focused != "" && focused != ui.Focused() {
		ui.RestoreFocus(focused)
	}
}

// neighbor is what takes the focus when the session that had it left the list: the same
// button of the next session, or else of the one before, or the project. It is empty if
// lost was not a button of a session. before is the list with that session.
func (v *projectsView) neighbor(before projectsContent, lost string) string {
	for at, project := range before.all() {
		i := before.numberOf(at)
		sessions := slices.Concat(project.Sessions, project.Archive.Sessions)
		for _, button := range []func(int, string) string{sessionRowID, sessionMenuID} {
			at := slices.IndexFunc(sessions, func(s state.Session) bool { return button(i, s.ID) == lost })
			if at < 0 {
				continue
			}
			others := slices.Clone(sessions[:at])
			slices.Reverse(others)
			for _, session := range slices.Concat(sessions[at+1:], others) {
				if _, ok := v.w.ui.Lookup(button(i, session.ID)); ok {
					return button(i, session.ID)
				}
			}
			if i == noProjectRow {
				return "no-project"
			}
			return fmt.Sprintf("project-%d", i)
		}
	}
	return ""
}

// revealOpen scrolls to the open session.
func (v *projectsView) revealOpen() {
	for at, project := range v.shown.all() {
		for _, session := range slices.Concat(project.Sessions, project.Archive.Sessions) {
			if session.Open {
				v.w.ui.Reveal(sessionRowID(v.shown.numberOf(at), session.ID))
			}
		}
	}
}
