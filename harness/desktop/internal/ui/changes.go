package ui

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/syntax"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/checkpoint"
)

// changesView shows what the session changed in the project, and undoes it.
type changesView struct {
	c     *chatView
	found checkpoint.Changes
	// path is the file that is shown, and part the last difference jumped to.
	path string
	part int
	// loading is set while the project is compared, and again when that has to be
	// repeated afterwards.
	loading, again bool

	list *fluidui.VirtualList
	diff *fluidui.DiffView

	summary, title, notice, said           *fluidui.Property[string]
	hasFile, hasDiff, hasNotice, hasSpoken *fluidui.Property[bool]
}

func newChangesView(c *chatView) *changesView {
	return &changesView{
		c:       c,
		summary: fluidui.NewProperty(""), title: fluidui.NewProperty(""), notice: fluidui.NewProperty(""), said: fluidui.NewProperty(""),
		hasFile: fluidui.NewProperty(false), hasDiff: fluidui.NewProperty(false), hasNotice: fluidui.NewProperty(false), hasSpoken: fluidui.NewProperty(false),
	}
}

func (v *changesView) element() fluidui.Element {
	button := func(id, label, icon string, do func()) fluidui.Element {
		return fluidui.Button(label).Icon(icon).ID(id).Variant(fluidui.Outline).Small().NoShrink().OnClick(do)
	}
	fill := &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)}
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			fluidui.Text("").BindText(v.summary).ID("changes-summary").FontSize(13).Muted().Grow(1),
			button("changes-refresh", "Refresh", "refresh-cw", v.refresh),
			button("changes-undo", "Undo last change", "undo-2", v.undo),
		).Gap(8).Align(fluidui.AlignCenter).NoShrink(),
		fluidui.Text("").BindText(v.said).ID("changes-said").FontSize(13).Fluid().NoShrink().BindVisible(v.hasSpoken),
		fluidui.FlexRow(
			fluidui.FlexColumn(fluidui.NewVirtualList(fluidui.VirtualListOptions{
				Flex: fill, RowHeight: 44, Paint: v.paintFile, AccessibleLabel: v.describeFile, OnSelect: v.open,
			}).ID("changes-files").Into(&v.list)).Width(fluidui.Px(260)).NoShrink(),
			fluidui.FlexColumn(
				fluidui.FlexRow(
					fluidui.Text("").BindText(v.title).ID("changes-title").FontSize(13).Weight(600).Truncate().Grow(1).Basis(fluidui.Px(0)),
					button("changes-previous", "Previous", "arrow-up", func() { v.jump(-1) }).BindVisible(v.hasDiff),
					button("changes-next", "Next", "arrow-down", func() { v.jump(1) }).BindVisible(v.hasDiff),
					button("changes-reveal", "Show in folder", "folder-open", v.reveal).BindVisible(v.hasFile),
				).Gap(8).Align(fluidui.AlignCenter).NoShrink(),
				fluidui.Text("").BindText(v.notice).ID("changes-notice").FontSize(13).Muted().Fluid().NoShrink().BindVisible(v.hasNotice),
				fluidui.NewDiffView(fluidui.DiffViewOptions{Flex: fill}).ID("changes-diff").Into(&v.diff).BindVisible(v.hasDiff),
			).Grow(1).Basis(fluidui.Px(0)).Gap(8),
		).Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).Gap(12).Align(fluidui.AlignStretch),
	).ID("changes").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).Gap(10).Padding(12, 16, 16, 16)
}

// refresh compares the project with its state at the start of the session.
func (v *changesView) refresh() {
	if v.loading {
		v.again = true
		return
	}
	v.loading = true
	v.c.background(func() {
		found, err := v.c.session.Changes(v.c.ctx)
		v.c.post(func() {
			v.loading = false
			if err != nil {
				v.c.w.report("Compare the project", err)
			} else {
				v.show(found)
			}
			if v.again {
				v.again = false
				v.refresh()
			}
		})
	})
}

func (v *changesView) show(found checkpoint.Changes) {
	v.found = found
	added, removed := 0, 0
	for _, file := range found.Files {
		added += file.Added
		removed += file.Removed
	}
	summary := "Nothing changed since this session started"
	switch len(found.Files) {
	case 0:
	case 1:
		summary = fmt.Sprintf("1 file changed  +%d −%d", added, removed)
	default:
		summary = fmt.Sprintf("%d files changed  +%d −%d", len(found.Files), added, removed)
	}
	if found.Incomplete != "" {
		summary += " · Maybe not all: " + found.Incomplete
	}
	v.summary.Set(summary)
	v.list.SetCount(len(found.Files))
	selected := max(0, slices.IndexFunc(found.Files, func(file checkpoint.Change) bool { return file.Path == v.path }))
	if len(found.Files) == 0 {
		v.path = ""
		v.present("", "", fluidui.TextDiff{})
		return
	}
	v.list.Select(selected)
	v.open(selected)
}

// open shows the difference of a file.
func (v *changesView) open(index int) {
	if index < 0 || index >= len(v.found.Files) {
		return
	}
	file := v.found.Files[index]
	v.path = file.Path
	v.c.background(func() {
		patch, err := v.c.session.Patch(v.c.ctx, file)
		diff := parsePatch(patch)
		v.c.post(func() {
			if v.path != file.Path {
				return
			}
			title := file.Path
			if file.From != "" {
				title = file.From + " → " + file.Path
			}
			v.present(title, patchNotice(file, patch, err), diff)
		})
	})
}

func (v *changesView) present(title, notice string, diff fluidui.TextDiff) {
	v.title.Set(title)
	v.notice.Set(notice)
	v.hasFile.Set(title != "")
	v.hasNotice.Set(notice != "")
	v.hasDiff.Set(len(diff.Lines) > 0)
	v.part = -1
	v.c.w.report("Show the difference", v.diff.SetLanguage(syntax.ForFilename(path.Base(v.path))))
	v.c.w.report("Show the difference", v.diff.SetDiff(diff))
}

// patchNotice says why there is no difference to show.
func patchNotice(file checkpoint.Change, patch string, err error) string {
	switch {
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
	case file.Kind == checkpoint.Modified:
		return "Only the permissions of the file changed."
	default:
		return "The file is empty."
	}
}

func (v *changesView) jump(by int) {
	count := v.diff.ChangeCount()
	if count == 0 {
		return
	}
	v.part = min(max(v.part+by, 0), count-1)
	v.c.w.report("Go to the change", v.diff.ScrollToChange(v.part))
}

func (v *changesView) reveal() {
	file := filepath.Join(v.c.session.Workspace(), filepath.FromSlash(v.path))
	go func() { v.c.w.report("Show the file", v.c.w.showFile(file)) }()
}

// undo takes back the last batch of changes of muxon.
func (v *changesView) undo() {
	v.c.background(func() {
		res, err := v.c.session.Undo()
		v.c.post(func() {
			if errors.Is(err, app.ErrBusy) {
				v.say("Stop the goal before you undo its changes.")
				return
			}
			did, problem := app.DescribeUndo(res, err)
			if problem != "" {
				v.c.note(sentence(problem), true)
				did = append(did, problem)
			}
			if err == nil && len(res.Restored) > 0 {
				v.c.chat.Undone()
				v.c.note(sentence(did[0]), false)
			}
			for i := range did {
				did[i] = sentence(did[i])
			}
			v.say(strings.Join(did, "\n"))
			v.refresh()
		})
	})
}

func (v *changesView) say(text string) {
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
	if file.Binary {
		parts[0] = "not text"
	}
	if file.Kind != checkpoint.Modified {
		parts = append(parts, string(file.Kind))
	}
	if folder := path.Dir(file.Path); folder != "." {
		parts = append(parts, folder)
	}
	return strings.Join(parts, " · ")
}

func (v *changesView) describeFile(index int) string {
	file := v.found.Files[index]
	return path.Base(file.Path) + ", " + details(file)
}

func (v *changesView) paintFile(r *fluidui.Renderer, index int, b fluidui.Rect, row fluidui.VirtualRowState) {
	file := v.found.Files[index]
	switch {
	case row.Selected:
		r.Fill(b, 6, r.Theme.Accent)
	case row.Hovered:
		r.Fill(b, 6, r.Theme.Muted)
	}
	r.Text(fluidui.Rect{X: b.X + 10, Y: b.Y + 4, W: b.W - 20, H: 18}, path.Base(file.Path), 13, 500, r.Theme.Foreground, false)
	r.Text(fluidui.Rect{X: b.X + 10, Y: b.Y + 23, W: b.W - 20, H: 16}, details(file), 11, 400, r.Theme.MutedForeground, false)
}
