package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	// worktreeRow is the height of a worktree in the list.
	worktreeRow = 66
	// worktreeDelete is the size of the button in a row.
	worktreeDelete = 28
)

// worktreesTab lists the git worktrees of the project, with what is only there and how large
// they are, and deletes those that the user does not need any more.
type worktreesTab struct {
	w *Window
	// c is the open session, or nil. unfollow ends the events from it.
	c        *chatView
	unfollow func()
	onScreen bool

	// project is the one whose worktrees are in list. here is the index of the one that the
	// open session works in, or -1.
	project string
	list    app.WorktreeList
	here    int
	// at is the folder of the selected one, or empty.
	at      string
	reading latest
	// deleting is set while worktrees are being deleted.
	deleting bool

	rows *fluidui.VirtualList

	about, summary, base, folder                     *fluidui.Property[string]
	hasAbout, needsTrust, hasProject, hasList, hasAt *fluidui.Property[bool]
	hasSession, isThere, canDelete, canDeleteAny     *fluidui.Property[bool]
}

func newWorktreesTab(w *Window) *worktreesTab {
	text, flag := func() *fluidui.Property[string] { return fluidui.NewProperty("") }, func() *fluidui.Property[bool] { return fluidui.NewProperty(false) }
	return &worktreesTab{
		w: w, unfollow: func() {}, here: -1,
		about: fluidui.NewProperty("Open a project to see its worktrees."), hasAbout: fluidui.NewProperty(true),
		summary: text(), base: text(), folder: text(),
		needsTrust: flag(), hasProject: flag(), hasList: flag(), hasAt: flag(), hasSession: flag(), isThere: flag(),
		canDelete: flag(), canDeleteAny: flag(),
	}
}

func (v *worktreesTab) label() (string, lucide.Icon) { return "Worktrees", lucide.FolderGit2 }

func (v *worktreesTab) element() fluidui.Element {
	icon := func(id, name, icon string, do func()) fluidui.Element {
		return fluidui.Button("").Icon(icon).ID(id).AccessibleName(name).WithTooltip(name).Variant(fluidui.Ghost).Small().NoShrink().OnClick(do)
	}
	fill := &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)}
	return fluidui.FlexColumn(
		fluidui.Text("").BindText(v.about).ID("worktrees-about").FontSize(13).Muted().Fluid().NoShrink().BindVisible(v.hasAbout),
		fluidui.Button("Trust this folder").ID("worktrees-trust").Variant(fluidui.Outline).Small().AlignSelf(fluidui.AlignStart).NoShrink().
			OnClick(func() { v.w.askTrust(v.c.session, nil) }).BindVisible(v.needsTrust),
		fluidui.FlexRow(
			fluidui.Text("").BindText(v.summary).ID("worktrees-summary").FontSize(13).Muted().Grow(1).Basis(fluidui.Px(0)),
			icon("worktrees-refresh", "Refresh", "refresh-cw", v.refresh),
		).Gap(8).Align(fluidui.AlignCenter).NoShrink().BindVisible(v.hasProject),
		fluidui.FlexColumn(fluidui.NewVirtualList(fluidui.VirtualListOptions{
			Flex: fill, RowHeight: worktreeRow, Paint: v.paint, AccessibleLabel: v.describe, OnSelect: v.pick, OnActivate: func(int) { v.open() },
			OnPress: v.press, OnKey: v.key,
		}).ID("worktrees-rows").AccessibleName("Worktrees of the project").Into(&v.rows)).
			ID("worktrees-list").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).BindVisible(v.hasList),
		fluidui.FlexRow(
			fluidui.Text("").BindText(v.folder).ID("worktrees-folder").FontSize(13).Muted().Truncate().Grow(1).Basis(fluidui.Px(0)),
			icon("worktrees-open", "Open its last session", "message-square", v.open).BindVisible(v.hasSession),
			icon("worktrees-copy", "Copy the folder", "copy", func() { v.w.copy(v.at) }),
			icon("worktrees-reveal", "Show in folder", "folder-open", v.reveal).BindVisible(v.isThere),
			icon("worktrees-delete", "Delete this worktree", "trash", func() { v.askDelete(v.rows.Selected()) }).BindVisible(v.canDelete),
		).Gap(4).Align(fluidui.AlignCenter).NoShrink().BindVisible(v.hasAt),
		fluidui.Text("").BindText(v.base).ID("worktrees-base").FontSize(12).Muted().Fluid().NoShrink().BindVisible(v.hasList),
		fluidui.Button("Delete worktrees…").Icon("trash").ID("worktrees-delete-all").Variant(fluidui.Outline).Small().AlignSelf(fluidui.AlignStart).NoShrink().
			OnClick(v.askDeleteAll).BindVisible(v.canDeleteAny),
	).ID("worktrees").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).Gap(8)
}

func (v *worktreesTab) shown() {
	v.onScreen = true
	v.refresh()
}

func (v *worktreesTab) hidden() {
	v.onScreen = false
	v.reading.stop()
}

func (v *worktreesTab) close() { v.unfollow() }

// follow keeps the list when another session of the same project is opened.
func (v *worktreesTab) follow(c *chatView) {
	v.unfollow()
	v.unfollow = func() {}
	v.reading.stop()
	v.c = c
	v.hasProject.Set(c != nil)
	if c == nil {
		v.project = ""
		v.show(app.WorktreeList{}, nil)
		return
	}
	_, v.unfollow = c.session.Subscribe(func(ev app.Event) {
		if _, finished := ev.(app.GoalFinished); finished {
			c.post(v.refresh)
		}
	})
	if project := c.session.Project(); !recent.Same(project, v.project) {
		v.project, v.at = project, ""
		v.show(app.WorktreeList{}, nil)
	} else if len(v.list.Worktrees) > 0 {
		v.at = ""
		v.show(v.list, nil)
	}
	v.refresh()
}

// refresh reads the list again. What was known of a worktree stays on the screen until there
// is something newer. A hidden tab waits until it is shown.
func (v *worktreesTab) refresh() {
	c := v.c
	if c == nil || !v.onScreen || v.deleting {
		return
	}
	if len(v.list.Worktrees) == 0 {
		v.summary.Set("Looking for worktrees…")
	}
	v.reading.run(c, func(ctx context.Context) func() {
		list, err := c.session.Worktrees(ctx)
		tell := func(do func()) {
			c.post(func() {
				if ctx.Err() == nil {
					do()
				}
			})
		}
		tell(func() { v.show(list, err) })
		list.Inspect(ctx, func(i int, w app.ProjectWorktree) { tell(func() { v.update(i, w) }) })
		return func() {}
	})
}

// show puts a list on the screen, or says why there is none.
func (v *worktreesTab) show(list app.WorktreeList, err error) {
	list.Worktrees = slices.Clone(list.Worktrees)
	for i, w := range list.Worktrees {
		at := slices.IndexFunc(v.list.Worktrees, func(old app.ProjectWorktree) bool { return old.Root == w.Root })
		if at >= 0 && w.State == nil {
			old := v.list.Worktrees[at]
			list.Worktrees[i].State, list.Worktrees[i].StateErr = old.State, old.StateErr
			list.Worktrees[i].Usage, list.Worktrees[i].UsageErr = old.Usage, old.UsageErr
		}
	}
	v.list, v.here = list, -1
	about := ""
	switch {
	case v.c == nil:
		about = "Open a project to see its worktrees."
	case err != nil:
		about = app.DescribeWorktreesError(err)
	default:
		v.here = list.Here(v.c.session.Workspace())
	}
	v.about.Set(about)
	v.hasAbout.Set(about != "")
	v.needsTrust.Set(errors.Is(err, app.ErrUntrusted))
	v.hasList.Set(len(list.Worktrees) > 0)
	v.base.Set(list.DescribeBase())
	v.sum()
	v.rows.SetCount(len(list.Worktrees))
	selected := slices.IndexFunc(list.Worktrees, func(w app.ProjectWorktree) bool { return w.Root == v.at })
	if selected < 0 {
		selected = max(v.here, min(0, len(list.Worktrees)-1))
	}
	v.rows.Select(selected)
	v.pick(selected)
}

// update takes in what was found out about a worktree.
func (v *worktreesTab) update(index int, w app.ProjectWorktree) {
	if w.Usage == nil && w.UsageErr == nil {
		w.Usage, w.UsageErr = v.list.Worktrees[index].Usage, v.list.Worktrees[index].UsageErr
	}
	v.list.Worktrees[index] = w
	v.sum()
}

func (v *worktreesTab) sum() {
	text := ""
	if len(v.list.Worktrees) > 0 {
		text = v.list.Describe()
	}
	if v.deleting {
		text = "Deleting…"
	}
	v.summary.Set(text)
	v.canDeleteAny.Set(!v.deleting && len(v.list.Deletable(false)) > 0)
	v.canDelete.Set(v.deletable(v.rows.Selected()))
}

// selected returns the worktree that the user picked.
func (v *worktreesTab) selected() (w app.ProjectWorktree, ok bool) {
	if at := v.rows.Selected(); at >= 0 && at < len(v.list.Worktrees) {
		return v.list.Worktrees[at], true
	}
	return app.ProjectWorktree{}, false
}

func (v *worktreesTab) pick(int) {
	w, ok := v.selected()
	v.at = w.Root
	folder := ""
	if ok {
		folder = shownName(filepath.Base(w.Root)) + " in " + shownName(filepath.Dir(w.Root))
	}
	v.folder.Set(folder)
	v.hasAt.Set(ok)
	v.isThere.Set(ok && !w.Gone)
	v.hasSession.Set(ok && !w.Gone && len(w.Sessions) > 0)
	v.canDelete.Set(v.deletable(v.rows.Selected()))
}

// deletable reports whether the worktree in a row has a button that deletes it.
func (v *worktreesTab) deletable(index int) bool {
	return !v.deleting && index >= 0 && index < len(v.list.Worktrees) && v.list.Keeps(index) == ""
}

// deleteButton is where the button of a row is.
func deleteButton(row fluidui.Rect) fluidui.Rect {
	return fluidui.Rect{X: row.X + row.W - worktreeDelete - 8, Y: row.Y + (row.H-worktreeDelete)/2, W: worktreeDelete, H: worktreeDelete}
}

// press takes a click on the button of a row.
func (v *worktreesTab) press(index int, x, y float64) bool {
	if !v.deletable(index) || !deleteButton(v.rows.RowBounds(index)).Contains(x, y) {
		return false
	}
	v.askDelete(index)
	return true
}

func (v *worktreesTab) key(index int, key fluidui.Key, _ fluidui.Modifiers) bool {
	if key != fluidui.KeyDelete || !v.deletable(index) {
		return false
	}
	v.askDelete(index)
	return true
}

// askDelete deletes one worktree when the user agrees.
func (v *worktreesTab) askDelete(index int) {
	if !v.deletable(index) {
		return
	}
	list, w, which := v.copied(), v.list.Worktrees[index], []int{index}
	v.w.ask("Delete this worktree?", shownName(w.Name())+"\n"+shownName(w.Root)+"\n\n"+list.DescribeDelete(which),
		choice{label: "Keep it"},
		choice{label: "Delete", variant: fluidui.Destructive, do: func() { v.delete(list, which, list.Finished(w)) }})
}

// askDeleteAll deletes every worktree, or only those whose work is merged, as the user chooses.
func (v *worktreesTab) askDeleteAll() {
	list := v.copied()
	all, merged := list.Deletable(false), list.Deletable(true)
	if v.deleting || len(all) == 0 {
		return
	}
	text := list.DescribeDelete(all)
	choices := []choice{{label: "Cancel"}}
	if len(merged) > 0 && len(merged) < len(all) {
		text += fmt.Sprintf("\n\n%d of %d have nothing uncommitted and no commits that are missing in %s.", len(merged), len(all), list.Base.Name)
		choices = append(choices, choice{label: fmt.Sprintf("Delete merged (%d)", len(merged)), do: func() { v.delete(list, merged, true) }})
	}
	choices = append(choices, choice{label: fmt.Sprintf("Delete all (%d)", len(all)), variant: fluidui.Destructive, do: func() { v.delete(list, all, len(merged) == len(all)) }})
	v.w.ask("Delete worktrees?", text, choices...)
}

// copied returns the list as the user sees it now.
func (v *worktreesTab) copied() app.WorktreeList {
	list := v.list
	list.Worktrees = slices.Clone(list.Worktrees)
	return list
}

// delete deletes worktrees away from the UI thread and reads the list again.
func (v *worktreesTab) delete(list app.WorktreeList, which []int, merged bool) {
	if v.deleting {
		return
	}
	v.deleting = true
	v.reading.stop()
	v.sum()
	v.w.closing.Go(func() {
		_, err := list.Delete(v.w.ctx, which, merged)
		v.w.ui.Post(func() {
			v.deleting = false
			v.w.report("Delete worktrees", err)
			v.sum()
			v.refresh()
			v.w.projects.refresh()
		})
	})
}

// open shows the session that was used last in the selected worktree.
func (v *worktreesTab) open() {
	w, ok := v.selected()
	if !ok || w.Gone || len(w.Sessions) == 0 {
		return
	}
	last := w.Sessions[0]
	project := last.Project
	if recent.Same(project, v.project) {
		project = v.project
	}
	v.w.openSaved(project, last.ID)
}

func (v *worktreesTab) reveal() {
	folder := v.at
	go func() { v.w.report("Show the folder", v.w.showFile(folder)) }()
}

// lines are what a row says: the name, the state, and the rest.
func (v *worktreesTab) lines(index int) (name, state, more string) {
	w := v.list.Worktrees[index]
	name = shownName(w.Name())
	if w.Main {
		name += " · project folder"
	}
	if index == v.here {
		name += " · this session"
	}
	var parts []string
	for _, part := range []string{w.DescribeUsage(time.Now()), w.DescribeSessions()} {
		if part != "" {
			parts = append(parts, part)
		}
	}
	return name, v.list.DescribeState(w), strings.Join(parts, " · ")
}

func (v *worktreesTab) describe(index int) string {
	name, state, more := v.lines(index)
	return strings.Join([]string{name, state, more, shownName(v.list.Worktrees[index].Root)}, ", ")
}

func (v *worktreesTab) paint(r *fluidui.Renderer, index int, b fluidui.Rect, row fluidui.VirtualRowState) {
	paintListRow(r, b, row)
	name, state, more := v.lines(index)
	weight, tone := 400, r.Theme.MutedForeground
	if w := v.list.Worktrees[index]; w.StateErr != nil || w.State != nil && w.State.Uncommitted+w.State.Unmerged > 0 {
		weight, tone = 500, r.Theme.Foreground
	}
	width := b.W - 20
	if row.Hovered && v.deletable(index) {
		button := deleteButton(b)
		width = button.X - b.X - 16
		r.ButtonWithIcons(button, "", fluidui.Outline, fluidui.State{}, fluidui.IconSlots{Leading: lucide.Trash})
	}
	r.Text(fluidui.Rect{X: b.X + 10, Y: b.Y + 5, W: width, H: 18}, name, 13, 500, r.Theme.Foreground, false)
	r.Text(fluidui.Rect{X: b.X + 10, Y: b.Y + 25, W: width, H: 16}, state, 12, weight, tone, false)
	r.Text(fluidui.Rect{X: b.X + 10, Y: b.Y + 43, W: width, H: 16}, more, 11, 400, r.Theme.MutedForeground, false)
}
