package ui

import (
	"context"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"
	"github.com/wailsapp/wails/v3/pkg/fluidui/syntax"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/git"
)

// The two ways to look at the changes.
const (
	uncommittedView = "Uncommitted"
	sessionView     = "This session"
)

// rowHeight is the height of a file in the list.
const rowHeight = 44

// changesTab shows what changed in the project since the last commit or since the session
// started, and undoes what the session did.
type changesTab struct {
	w *Window
	// c is the open session, or nil. unfollow ends the events from it.
	c        *chatView
	unfollow func()
	onScreen bool

	// wanted is the view that the user picked, and found what is on the screen.
	wanted string
	found  comparison
	// at is the file that is open. drawn and patch are the difference on the screen, and
	// part is the last change jumped to.
	at, drawn fileKey
	patch     string
	part      int
	// comparing and opening are the work for the list and for the file.
	comparing, opening latest

	list *fluidui.VirtualList
	diff *fluidui.DiffView

	about, summary, title, notice, said                    *fluidui.Property[string]
	hasViews, hasUndo, hasAbout, needsTrust, hasFiles      *fluidui.Property[bool]
	hasFile, hasDiff, hasNotice, hasSpoken, hasShownFolder *fluidui.Property[bool]
}

// comparison is the project compared with an earlier state.
type comparison struct {
	view  string
	files []checkpoint.Change
	patch func(context.Context, checkpoint.Change) (string, error)
	// about says what the user must know about this comparison.
	about string
	// incomplete says why files may be missing.
	incomplete string
	// alone is set when the other view has nothing to compare with.
	alone bool
	err   error
}

// fileKey tells the files of a comparison apart. A path can be there twice, see
// [git.Changes].
type fileKey struct {
	path string
	kind checkpoint.ChangeKind
}

func newChangesTab(w *Window) *changesTab {
	text, flag := func() *fluidui.Property[string] { return fluidui.NewProperty("") }, func() *fluidui.Property[bool] { return fluidui.NewProperty(false) }
	return &changesTab{
		w: w, unfollow: func() {}, wanted: uncommittedView,
		about: fluidui.NewProperty("Open a project to see what changed in it."), hasAbout: fluidui.NewProperty(true),
		summary: text(), title: text(), notice: text(), said: text(),
		hasViews: flag(), hasUndo: flag(), needsTrust: flag(), hasFiles: flag(),
		hasFile: flag(), hasDiff: flag(), hasNotice: flag(), hasSpoken: flag(), hasShownFolder: flag(),
	}
}

func (v *changesTab) label() (string, lucide.Icon) { return "Changes", lucide.FileDiff }

func (v *changesTab) element() fluidui.Element {
	icon := func(id, name, icon string, do func()) fluidui.Element {
		return fluidui.Button("").Icon(icon).ID(id).AccessibleName(name).WithTooltip(name).Variant(fluidui.Ghost).Small().NoShrink().OnClick(do)
	}
	line := func(id string, text *fluidui.Property[string], shown *fluidui.Property[bool]) fluidui.Element {
		return fluidui.Text("").BindText(text).ID(id).FontSize(13).Muted().Fluid().NoShrink().BindVisible(shown)
	}
	fill := &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)}
	return fluidui.FlexColumn(
		fluidui.NewTabs(fluidui.TabsProps{
			Items: []fluidui.TabItem{{Value: uncommittedView, Text: uncommittedView}, {Value: sessionView, Text: sessionView}}, OnChange: v.pick,
		}).ID("changes-view").AccessibleName("Compare with").Fluid().Height(fluidui.Px(32)).NoShrink().BindVisible(v.hasViews),
		line("changes-about", v.about, v.hasAbout),
		fluidui.Button("Trust this folder").ID("changes-trust").Variant(fluidui.Outline).Small().AlignSelf(fluidui.AlignStart).NoShrink().
			OnClick(func() { v.w.askTrust(v.c.session, nil) }).BindVisible(v.needsTrust),
		fluidui.FlexRow(
			fluidui.Text("").BindText(v.summary).ID("changes-summary").FontSize(13).Muted().Grow(1).Basis(fluidui.Px(0)),
			icon("changes-refresh", "Refresh", "refresh-cw", v.refresh),
		).Gap(8).Align(fluidui.AlignCenter).NoShrink(),
		fluidui.Button("Undo last change").Icon("undo-2").ID("changes-undo").Variant(fluidui.Outline).Small().AlignSelf(fluidui.AlignStart).NoShrink().
			OnClick(v.undo).BindVisible(v.hasUndo),
		fluidui.Text("").BindText(v.said).ID("changes-said").FontSize(13).Fluid().NoShrink().BindVisible(v.hasSpoken),
		fluidui.FlexColumn(fluidui.NewVirtualList(fluidui.VirtualListOptions{
			Flex: fill, RowHeight: rowHeight, Paint: v.paintFile, AccessibleLabel: v.describeFile, OnSelect: v.open,
		}).ID("changes-files").Into(&v.list)).ID("changes-list").Fluid().MaxHeight(fluidui.Percent(40)).NoShrink().BindVisible(v.hasFiles),
		fluidui.FlexRow(
			fluidui.Text("").BindText(v.title).ID("changes-title").FontSize(13).Weight(600).Truncate().Grow(1).Basis(fluidui.Px(0)),
			icon("changes-previous", "Previous change", "arrow-up", func() { v.jump(-1) }).BindVisible(v.hasDiff),
			icon("changes-next", "Next change", "arrow-down", func() { v.jump(1) }).BindVisible(v.hasDiff),
			icon("changes-open", "Open in Files", "folder-tree", func() { v.w.openInFiles(v.at.path) }).BindVisible(v.hasShownFolder),
			icon("changes-reveal", "Show in folder", "folder-open", v.reveal).BindVisible(v.hasShownFolder),
		).Gap(4).Align(fluidui.AlignCenter).NoShrink().BindVisible(v.hasFile),
		line("changes-notice", v.notice, v.hasNotice),
		fluidui.NewDiffView(fluidui.DiffViewOptions{Flex: fill}).ID("changes-diff").Into(&v.diff).BindVisible(v.hasDiff),
	).ID("changes").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).Gap(8)
}

func (v *changesTab) shown() {
	v.onScreen = true
	v.refresh()
}

func (v *changesTab) hidden() { v.onScreen = false }

func (v *changesTab) close() { v.unfollow() }

func (v *changesTab) follow(c *chatView) {
	v.unfollow()
	v.unfollow = func() {}
	if v.c != c {
		v.c, v.wanted = c, uncommittedView
		v.comparing.stop()
		v.say("")
		v.show(comparison{view: v.wanted, alone: true})
		v.w.report("Show the changes", v.w.ui.SetTabsValue("changes-view", v.wanted))
	}
	if c != nil {
		_, v.unfollow = c.session.Subscribe(func(ev app.Event) {
			if _, finished := ev.(app.GoalFinished); finished {
				c.post(v.refresh)
			}
		})
	}
	v.refresh()
}

// pick turns to a view.
func (v *changesTab) pick(view string) {
	if v.wanted == view {
		return
	}
	v.wanted = view
	v.say("")
	v.refresh()
}

// refresh compares the project again. A hidden tab waits until it is shown.
func (v *changesTab) refresh() {
	c, view := v.c, v.wanted
	if c == nil || !v.onScreen {
		return
	}
	v.comparing.run(c, func(ctx context.Context) func() {
		found := compare(ctx, c.session, view)
		return func() { v.show(found) }
	})
}

// compare looks for the changes of a view. Without git only those of the session are left.
func compare(ctx context.Context, session *app.Session, view string) comparison {
	alone := ""
	if view == uncommittedView {
		found, err := session.Uncommitted(ctx)
		switch {
		case errors.Is(err, app.ErrNoProject):
			alone = "This chat has no project and no git repository, so muxon can only show what changed in this chat."
		case errors.Is(err, git.ErrNoRepository):
			alone = "This folder is not in a git repository, so muxon can only show what changed in this session."
		case errors.Is(err, git.ErrNotInstalled):
			alone = "muxon did not find the git program, so it can only show what changed in this session."
		default:
			return comparison{
				view: view, files: found.Files, incomplete: found.Incomplete, about: aboutRepository(session.Workspace(), found), err: err,
				patch: func(ctx context.Context, file checkpoint.Change) (string, error) {
					return session.UncommittedPatch(ctx, found, file)
				},
			}
		}
	}
	found, err := session.Changes(ctx)
	return comparison{
		view: sessionView, files: found.Files, incomplete: found.Incomplete, about: alone, alone: alone != "", patch: session.Patch, err: err,
	}
}

// aboutRepository says what is special about the repository of a project.
func aboutRepository(folder string, found git.Changes) string {
	var lines []string
	if found.Part {
		lines = append(lines, fmt.Sprintf("Only changes in %s are here. It is a part of the repository %s, which may have others.", filepath.Base(folder), found.Repository))
	}
	if found.NoCommits {
		lines = append(lines, "The repository has no commit yet, so every file is new.")
	}
	return strings.Join(lines, "\n")
}

// show puts a comparison on the screen, and keeps the file that is open if it still
// changed.
func (v *changesTab) show(found comparison) {
	v.opening.stop()
	v.found = found
	v.needsTrust.Set(errors.Is(found.err, app.ErrUntrusted))
	about := found.about
	switch {
	case v.c == nil:
		about = "Open a project to see what changed in it."
	case v.needsTrust.Get():
		about = "A repository can make git run programs, so muxon uses git only in a folder that you trust."
	case found.err != nil:
		about = "The project could not be compared: " + found.err.Error()
	}
	v.about.Set(about)
	v.hasAbout.Set(about != "")
	v.hasViews.Set(!found.alone)
	v.hasUndo.Set(found.view == sessionView)
	v.summary.Set(found.summary())
	v.hasFiles.Set(len(found.files) > 0)
	v.list.SetCount(len(found.files))
	if holder, ok := v.w.ui.Lookup("changes-list"); ok {
		holder.Flex.Height = fluidui.Px(rowHeight * float64(len(found.files)))
	}
	if len(found.files) == 0 {
		v.at = fileKey{}
		v.present("", checkpoint.Change{}, nil)
		return
	}
	selected := max(0, slices.IndexFunc(found.files, func(file checkpoint.Change) bool { return keyOf(file) == v.at }))
	v.list.Select(selected)
	v.open(selected)
}

func keyOf(file checkpoint.Change) fileKey { return fileKey{path: file.Path, kind: file.Kind} }

// summary counts what changed. It is empty when nothing was compared.
func (f comparison) summary() string {
	if f.err != nil || f.patch == nil {
		return ""
	}
	added, removed := 0, 0
	for _, file := range f.files {
		added += file.Added
		removed += file.Removed
	}
	summary := fmt.Sprintf("%d files changed  +%d −%d", len(f.files), added, removed)
	switch {
	case len(f.files) == 1:
		summary = fmt.Sprintf("1 file changed  +%d −%d", added, removed)
	case len(f.files) == 0 && f.view == sessionView:
		summary = "Nothing changed since this session started"
	case len(f.files) == 0:
		summary = "Nothing changed since the last commit"
	}
	if f.incomplete != "" {
		summary += " · Maybe not all: " + f.incomplete
	}
	return summary
}

// open shows the difference of a file.
func (v *changesTab) open(index int) {
	if index < 0 || index >= len(v.found.files) {
		return
	}
	file, read := v.found.files[index], v.found.patch
	v.at = keyOf(file)
	v.opening.run(v.c, func(ctx context.Context) func() {
		patch, err := read(ctx, file)
		return func() { v.present(patch, file, err) }
	})
}

// present shows a patch. The same patch as before stays where the user scrolled it.
func (v *changesTab) present(patch string, file checkpoint.Change, err error) {
	title := shownName(file.Path)
	if file.From != "" {
		title = shownName(file.From) + " → " + title
	}
	notice := ""
	if file.Path != "" {
		notice = patchNotice(file, patch, err)
	}
	v.title.Set(title)
	v.notice.Set(notice)
	v.hasFile.Set(title != "")
	v.hasShownFolder.Set(title != "" && file.Kind != checkpoint.Deleted)
	v.hasNotice.Set(notice != "")
	if keyOf(file) == v.drawn && patch == v.patch {
		return
	}
	diff := parsePatch(patch)
	v.hasDiff.Set(len(diff.Lines) > 0)
	v.drawn, v.patch, v.part = keyOf(file), patch, -1
	v.w.report("Show the difference", v.diff.SetLanguage(syntax.ForFilename(path.Base(file.Path))))
	v.w.report("Show the difference", v.diff.SetDiff(diff))
}

// patchNotice says why there is no difference to show.
func patchNotice(file checkpoint.Change, patch string, err error) string {
	switch {
	case errors.Is(err, checkpoint.ErrRepository):
		return "This folder is a git repository of its own, so its files are not compared here."
	case errors.Is(err, checkpoint.ErrBinary):
		return "This file is not text, so there is nothing to compare."
	case errors.Is(err, checkpoint.ErrTooLarge):
		return "This file is too large to compare."
	case err != nil:
		return "This file could not be compared: " + err.Error()
	case patch != "":
		return ""
	case file.Kind == checkpoint.Renamed:
		return "Only the name changed."
	case file.Kind == checkpoint.Conflicted:
		return "This file has a merge conflict. Its text is that of the last commit."
	case file.Kind == checkpoint.Modified:
		return "Only the permissions of the file changed."
	default:
		return "The file is empty."
	}
}

func (v *changesTab) jump(by int) {
	count := v.diff.ChangeCount()
	if count == 0 {
		return
	}
	v.part = min(max(v.part+by, 0), count-1)
	v.w.report("Go to the change", v.diff.ScrollToChange(v.part))
}

func (v *changesTab) reveal() {
	file := filepath.Join(v.c.session.Workspace(), filepath.FromSlash(v.at.path))
	go func() { v.w.report("Show the file", v.w.showFile(file)) }()
}

// undo takes back the last batch of changes of muxon.
func (v *changesTab) undo() {
	c := v.c
	c.background(func() {
		res, err := c.session.Undo()
		c.post(func() {
			if errors.Is(err, app.ErrBusy) {
				v.say("Stop the goal before you undo its changes.")
				return
			}
			did, problem := app.DescribeUndo(res, err)
			if problem != "" {
				c.note(sentence(problem), true)
				did = append(did, problem)
			}
			if err == nil && len(res.Restored) > 0 {
				c.chat.Undone()
				c.note(sentence(did[0]), false)
			}
			for i := range did {
				did[i] = sentence(did[i])
			}
			v.say(strings.Join(did, "\n"))
			v.refresh()
		})
	})
}

func (v *changesTab) say(text string) {
	v.said.Set(text)
	v.hasSpoken.Set(text != "")
}

func sentence(text string) string {
	first, rest := text[:1], text[1:]
	return strings.ToUpper(first) + rest
}

// details are the counts, the kind and the folder of a file.
func details(file checkpoint.Change) string {
	parts := []string{fmt.Sprintf("+%d −%d", file.Added, file.Removed)}
	switch {
	case file.Repository:
		parts[0] = "git repository"
	case file.Binary:
		parts[0] = "not text"
	case file.Large:
		parts[0] = "too large to compare"
	}
	if file.Kind != checkpoint.Modified {
		parts = append(parts, string(file.Kind))
	}
	if folder := path.Dir(file.Path); folder != "." {
		parts = append(parts, shownName(folder))
	}
	return strings.Join(parts, " · ")
}

// shownName is a name that fits on one line. The name of a file can hold line breaks and
// characters that change the text around them.
func shownName(name string) string {
	if utf8.ValidString(name) && !strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return name
	}
	return strconv.Quote(name)
}

func (v *changesTab) describeFile(index int) string {
	file := v.found.files[index]
	return shownName(path.Base(file.Path)) + ", " + details(file)
}

func (v *changesTab) paintFile(r *fluidui.Renderer, index int, b fluidui.Rect, row fluidui.VirtualRowState) {
	file := v.found.files[index]
	paintListRow(r, b, row)
	r.Text(fluidui.Rect{X: b.X + 10, Y: b.Y + 4, W: b.W - 20, H: 18}, shownName(path.Base(file.Path)), 13, 500, r.Theme.Foreground, false)
	r.Text(fluidui.Rect{X: b.X + 10, Y: b.Y + 23, W: b.W - 20, H: 16}, details(file), 11, 400, r.Theme.MutedForeground, false)
}

// latest runs work of which only the last result counts.
type latest struct{ cancel context.CancelFunc }

// scope is what work belongs to: a chat or the whole window. The work ends with it.
type scope struct {
	ctx context.Context
	// background runs work away from the UI thread, and post something on it.
	background, post func(func())
}

func (c *chatView) scope() scope { return scope{c.ctx, c.background, c.post} }

func (w *Window) scope() scope {
	return scope{w.ctx, w.closing.Go, func(do func()) { w.ui.Post(do) }}
}

// run is [latest.runIn] for the open session.
func (l *latest) run(c *chatView, work func(context.Context) func()) { l.runIn(c.scope(), work) }

// runIn does work away from the UI thread and then what work returns on it, unless a later
// call or [latest.stop] came first, or the scope is gone, such as a session that is no longer
// open.
func (l *latest) runIn(in scope, work func(context.Context) func()) {
	l.stop()
	ctx, cancel := context.WithCancel(in.ctx)
	l.cancel = cancel
	in.background(func() {
		show := work(ctx)
		in.post(func() {
			if ctx.Err() == nil {
				show()
			}
		})
	})
}

func (l *latest) stop() {
	if l.cancel != nil {
		l.cancel()
	}
}
