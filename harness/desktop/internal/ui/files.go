package ui

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"
	"github.com/wailsapp/wails/v3/pkg/fluidui/syntax"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/files"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

const (
	// treeShare is the part of the tab, in percent, that the tree keeps beside an open file.
	treeShare = 40
	// leastShare is the least that the tree or the file can be made.
	leastShare = 15
)

// filesTab shows the folders of the project, and the text of one file below them. It
// changes nothing.
type filesTab struct {
	w *Window
	// c is the open session, or nil. unfollow ends the events from it. root is its folder.
	c        *chatView
	unfollow func()
	root     string
	onScreen bool

	// listed holds the folders that were read, opened those that the user opened, and
	// unread those that are to be read. rows are the entries on the screen.
	listed         map[string]files.Folder
	opened, unread map[string]bool
	rows           map[string]files.Entry
	// goal is a path to select as soon as its folder was read.
	goal string

	// wanted is the file that the user opened, and at the one on the screen. Both are
	// empty when there is none.
	wanted, at string
	content    files.File
	// share is how much of the tab the tree keeps beside a file, in percent.
	share float64
	// reading and loading are the work for the tree and for the file, and seeking is what
	// comes before both when another tab asks for a file.
	reading, loading, seeking latest

	tree *fluidui.TreeView
	text *fluidui.TextView
	// spoken is the text for a screen reader.
	spoken fileText

	project, about, title, notice             *fluidui.Property[string]
	hasProject, hasAbout, hasText, hasNotices *fluidui.Property[bool]
}

func newFilesTab(w *Window) *filesTab {
	v := &filesTab{
		w: w, unfollow: func() {}, share: treeShare,
		project: fluidui.NewProperty(""), about: fluidui.NewProperty("Open a project to see its files."),
		title: fluidui.NewProperty(""), notice: fluidui.NewProperty(""),
		hasProject: fluidui.NewProperty(false), hasAbout: fluidui.NewProperty(true),
		hasText: fluidui.NewProperty(false), hasNotices: fluidui.NewProperty(false),
	}
	v.forget()
	return v
}

func (v *filesTab) label() (string, lucide.Icon) { return "Files", lucide.FolderTree }

func (v *filesTab) element() fluidui.Element {
	icon := func(id, name, icon string, do func()) fluidui.Element {
		return fluidui.Button("").Icon(icon).ID(id).AccessibleName(name).WithTooltip(name).Variant(fluidui.Ghost).Small().NoShrink().OnClick(do)
	}
	fill := &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)}
	tree := fluidui.NewTreeView(fluidui.TreeViewOptions{
		Flex: fill, RowHeight: 26, TextSize: 13, Indent: 16, ManualPress: true, RowTooltip: v.describe, OnActivate: v.activate, OnExpand: v.expanded,
	}).ID("files-tree").AccessibleName("Files of the project").Into(&v.tree)
	tree.Widget.OnPointer = v.press
	text := fluidui.NewTextView(fluidui.TextViewOptions{Flex: fill, LineNumbers: true}).ID("files-text").Into(&v.text).BindVisible(v.hasText)
	text.Widget.Accessibility = &fluidui.AccessibilityOptions{Role: fluidui.AccessibilityTextArea, Label: &v.spoken.name, TextSource: &v.spoken}
	pane := func(id string, children ...fluidui.Element) fluidui.Element {
		return fluidui.FlexColumn(children...).ID(id).Fluid().MinHeight(fluidui.Px(0))
	}
	file := pane("files-file",
		fluidui.FlexRow(
			fluidui.Text("").BindText(v.title).ID("files-title").FontSize(13).Weight(600).Truncate().Grow(1).Basis(fluidui.Px(0)),
			icon("files-copy", "Copy the text", "copy", func() { v.w.copy(v.content.Text) }).BindVisible(v.hasText),
			icon("files-copy-path", "Copy the path", "link", func() { v.w.copy(v.full(v.at)) }),
			icon("files-reveal", "Show in folder", "folder-open", v.reveal),
			icon("files-close", "Close the file", "x", v.closeFile),
		).Gap(4).Align(fluidui.AlignCenter).NoShrink(),
		fluidui.Text("").BindText(v.notice).ID("files-notice").FontSize(13).Muted().Fluid().NoShrink().BindVisible(v.hasNotices),
		text,
	).Gap(4).Padding(8, 0, 0, 0)
	file.Widget.Hidden = true
	least := fluidui.ResizablePanelOptions{MinSize: leastShare}
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			fluidui.Text("").BindText(v.project).ID("files-project").FontSize(13).Muted().Truncate().Grow(1).Basis(fluidui.Px(0)),
			icon("files-refresh", "Refresh", "refresh-cw", v.refresh),
		).Gap(8).Align(fluidui.AlignCenter).NoShrink().BindVisible(v.hasProject),
		fluidui.Text("").BindText(v.about).ID("files-about").FontSize(13).Muted().Fluid().NoShrink().BindVisible(v.hasAbout),
		fluidui.NewResizable(fluidui.ResizableProps{
			Options:  fluidui.ResizableOptions{Vertical: true, WithHandle: true, Panels: map[string]fluidui.ResizablePanelOptions{"files-list": least, "files-file": least}},
			OnCommit: v.resized,
		}, pane("files-list", tree).Padding(2), file).ID("files-split").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).BindVisible(v.hasProject),
	).ID("files").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).Gap(8)
}

func (v *filesTab) shown() {
	v.onScreen = true
	v.refresh()
}

func (v *filesTab) hidden() { v.onScreen = false }

func (v *filesTab) close() { v.unfollow() }

// follow keeps everything as it is when another session of the same project is opened.
func (v *filesTab) follow(c *chatView) {
	v.unfollow()
	v.unfollow = func() {}
	v.reading.stop()
	v.loading.stop()
	v.seeking.stop()
	root := ""
	if c != nil {
		root = c.session.Workspace()
		_, v.unfollow = c.session.Subscribe(func(ev app.Event) {
			if _, finished := ev.(app.GoalFinished); finished {
				c.post(v.refresh)
			}
		})
	}
	v.c = c
	if v.root != root {
		v.root = root
		v.forget()
		v.closeFile()
		v.project.Set(shownName(filepath.Base(root)))
		v.hasProject.Set(c != nil)
		v.hasAbout.Set(c == nil)
		v.draw()
	}
	v.refresh()
}

// forget drops what is known about the folders of the last project.
func (v *filesTab) forget() {
	v.listed, v.rows = map[string]files.Folder{}, map[string]files.Entry{}
	v.opened, v.unread = map[string]bool{}, map[string]bool{}
	v.goal = ""
}

// full returns the path that the system knows.
func (v *filesTab) full(name string) string { return filepath.Join(v.root, filepath.FromSlash(name)) }

// refresh reads the open folders and the open file again. A hidden tab waits until it is
// shown.
func (v *filesTab) refresh() {
	if v.c == nil || !v.onScreen {
		return
	}
	v.read(".")
	if v.wanted != "" {
		v.load()
	}
}

// read reads a folder and the open ones in it. It includes what an earlier call has not
// finished, because this one replaces it.
func (v *filesTab) read(folder string) {
	v.unread[folder] = true
	for inner := range v.opened {
		if v.inView(inner, folder) {
			v.unread[inner] = true
		}
	}
	var wanted []string
	for path := range v.unread {
		wanted = append(wanted, path)
	}
	project := files.In(v.root)
	v.reading.run(v.c, func(ctx context.Context) func() {
		found := project.Folders(ctx, wanted)
		return func() {
			clear(v.unread)
			v.list(found)
		}
	})
}

// inView reports whether inner is in folder, with only open folders between them.
func (v *filesTab) inView(inner, folder string) bool {
	for inner != "." {
		inner = path.Dir(inner)
		if inner == folder {
			return true
		}
		if !v.opened[inner] {
			return false
		}
	}
	return false
}

// list takes in what was read.
func (v *filesTab) list(found []files.Folder) {
	for _, folder := range found {
		v.listed[folder.Path] = folder
	}
	v.about.Set("")
	if err := v.listed["."].Err; err != nil {
		v.about.Set(folderProblem(err))
	}
	v.hasAbout.Set(v.about.Get() != "")
	v.draw()
	v.goal = ""
}

// draw makes the tree match what is known. The rows that are still there stay open,
// selected and in place. The row of the open file is selected again when it comes back.
func (v *filesTab) draw() {
	clear(v.rows)
	var opened []string
	for folder := range v.opened {
		opened = append(opened, nodeID(folder))
	}
	v.w.report("Show the files", v.tree.SetTree(v.nodes(nil, "."), opened))
	goal := v.goal
	if goal == "" && v.tree.State().Selected == "" {
		goal = v.at
	}
	if _, there := v.rows[goal]; there {
		v.w.report("Show the files", v.tree.Select(nodeID(goal)))
	}
}

// nodes adds the rows inside a folder.
func (v *filesTab) nodes(nodes []fluidui.TreeNode, folder string) []fluidui.TreeNode {
	found, read := v.listed[folder]
	if !read {
		return nodes
	}
	for _, entry := range found.Entries {
		v.rows[entry.Path] = entry
		nodes = append(nodes, fluidui.TreeNode{
			ID: nodeID(entry.Path), Parent: nodeID(folder), Text: shownName(entry.Name), Detail: linkDetail(entry),
			Icon: entryIcon(entry), Branch: entry.Folder, Muted: entry.Ignored,
		})
		if entry.Folder && v.opened[entry.Path] {
			nodes = v.nodes(nodes, entry.Path)
		}
	}
	if remark := folderRemark(found); remark != "" {
		nodes = append(nodes, fluidui.TreeNode{ID: "remark:" + nodeID(folder), Parent: nodeID(folder), Text: remark, Disabled: true})
	}
	return nodes
}

// nodeID is the ID of the row of a path. A path can hold bytes that are not text.
func nodeID(name string) string {
	if name == "." {
		return ""
	}
	return strconv.Quote(name)
}

// nodePath is the path of a row, or "" if the row has none.
func nodePath(id string) string {
	name, err := strconv.Unquote(id)
	if err != nil {
		return ""
	}
	return name
}

func entryIcon(entry files.Entry) lucide.Icon {
	switch {
	case entry.Link != "" && entry.Folder:
		return lucide.FolderSymlink
	case entry.Link != "":
		return lucide.FileSymlink
	case entry.Folder:
		return lucide.Folder
	default:
		return lucide.File
	}
}

// linkDetail says where a link leads, and why it is not followed.
func linkDetail(entry files.Entry) string {
	if entry.Link == "" {
		return ""
	}
	detail := "→ " + shownName(entry.Link)
	switch {
	case errors.Is(entry.Blocked, files.ErrOutside):
		detail += " · outside the project"
	case errors.Is(entry.Blocked, files.ErrLoop):
		detail += " · a folder around it"
	case entry.Blocked != nil:
		detail += " · missing"
	}
	return detail
}

// folderRemark is the last row of a folder that does not show everything.
func folderRemark(folder files.Folder) string {
	switch {
	case folder.Err != nil && folder.Path != ".":
		return folderProblem(folder.Err)
	case folder.Left > 0:
		return fmt.Sprintf("%d more are not shown", folder.Left)
	case folder.Err == nil && len(folder.Entries) == 0:
		return "Empty"
	default:
		return ""
	}
}

func folderProblem(err error) string {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "This folder is gone."
	case errors.Is(err, fs.ErrPermission):
		return "The system does not let muxon read this folder."
	default:
		return "This folder could not be read: " + err.Error()
	}
}

// describe is what a row says when the pointer rests on it.
func (v *filesTab) describe(id string) string {
	entry, there := v.rows[nodePath(id)]
	if !there {
		return ""
	}
	parts := []string{shownName(entry.Path)}
	if detail := linkDetail(entry); detail != "" {
		parts = append(parts, detail)
	}
	if entry.Ignored {
		parts = append(parts, "ignored")
	}
	return strings.Join(parts, " · ")
}

// press opens the row under the pointer, whether it is a file or a folder.
func (v *filesTab) press(event fluidui.PointerEvent) bool {
	if event.Phase != fluidui.PointerPress {
		return false
	}
	bounds, _ := v.w.ui.Bounds("files-tree")
	id, there := v.tree.RowAt(bounds.X+event.X, bounds.Y+event.Y)
	if !there || nodePath(id) == "" {
		return false
	}
	v.w.report("Select the file", v.tree.Select(id))
	v.activate(id)
	return true
}

// activate opens a file, or opens or closes a folder.
func (v *filesTab) activate(id string) {
	entry, there := v.rows[nodePath(id)]
	if !there {
		return
	}
	if !entry.Folder {
		v.open(entry.Path)
		return
	}
	change := fluidui.TreeExpansion{ID: id, Expanded: !v.opened[entry.Path]}
	v.w.report("Open the folder", v.tree.SetExpanded(id, change.Expanded))
	v.expanded(change)
}

func (v *filesTab) expanded(change fluidui.TreeExpansion) {
	folder := nodePath(change.ID)
	if !change.Expanded {
		delete(v.opened, folder)
		return
	}
	v.opened[folder] = true
	v.read(folder)
}

// open shows a file.
func (v *filesTab) open(name string) {
	v.seeking.stop()
	v.wanted = name
	v.load()
}

func (v *filesTab) load() {
	name, project := v.wanted, files.In(v.root)
	v.loading.run(v.c, func(context.Context) func() {
		content, err := project.File(name)
		return func() { v.present(name, content, err) }
	})
}

// present shows what was read from a file. The same text stays where the user scrolled it.
func (v *filesTab) present(name string, content files.File, err error) {
	entry := v.rows[name]
	if errors.Is(err, files.ErrFolder) && entry.Blocked == nil {
		v.closeFile()
		v.opened[name] = true
		v.read(".")
		return
	}
	notes := content.Notes
	switch {
	case errors.Is(err, files.ErrFolder):
		notes = []string{files.Reason(entry.Blocked)}
	case err != nil:
		notes = []string{files.Reason(err)}
	}
	title := shownName(path.Base(name))
	if folder := path.Dir(name); folder != "." {
		title += " · " + shownName(folder)
	}
	v.title.Set(title)
	v.notice.Set(strings.Join(notes, "\n"))
	v.hasNotices.Set(len(notes) > 0)
	v.hasText.Set(content.Text != "")
	same := name == v.at
	x, y := 0.0, 0.0
	if same {
		x, y = v.text.Root().ScrollX, v.text.Root().ScrollY
	}
	if !same || content.Shown != v.content.Shown {
		v.w.report("Show the file", v.text.SetLanguage(syntax.ForFilename(path.Base(name))))
		v.w.report("Show the file", v.text.SetText(content.Shown))
		v.w.report("Show the file", v.w.ui.ScrollTo("files-text", x, y))
		v.spoken.set("Text of "+shownName(path.Base(name)), content.Shown)
	}
	v.at, v.content = name, content
	v.divide()
}

// closeFile gives the whole tab back to the tree.
func (v *filesTab) closeFile() {
	v.seeking.stop()
	v.loading.stop()
	v.wanted, v.at, v.content = "", "", files.File{}
	v.w.report("Close the file", v.text.SetText(""))
	v.spoken.set("", "")
	v.divide()
}

// divide shows the file below the tree, or the tree alone.
func (v *filesTab) divide() {
	pane, _ := v.w.ui.Lookup("files-file")
	open := v.at != ""
	if pane.Hidden != open {
		return
	}
	inside := strings.HasPrefix(v.w.ui.Focused(), "files-") && v.w.ui.Focused() != "files-tree"
	pane.Hidden = !open
	shares := map[string]float64{"files-list": 100}
	if open {
		shares = map[string]float64{"files-list": v.share, "files-file": 100 - v.share}
	}
	v.w.report("Show the file", v.w.ui.SetResizableLayout("files-split", shares))
	if !open && inside {
		v.w.ui.FocusWidget("files-tree")
	}
	if open {
		v.w.ui.Post(v.keepInView)
	}
}

// keepInView scrolls to the selected row, which an opened file can cover. It runs after the
// layout that gave the tree its new height.
func (v *filesTab) keepInView() {
	selected := v.tree.State().Selected
	if _, there := v.tree.RowBounds(selected); there {
		v.w.report("Show the file", v.tree.Select(selected))
	}
}

// resized remembers how the user divided the tab.
func (v *filesTab) resized(sizes []fluidui.ResizablePanelSize) {
	for _, size := range sizes {
		if size.ID == "files-list" && len(sizes) == 2 {
			v.share = size.Size
		}
	}
}

func (v *filesTab) reveal() { v.w.reveal(v.full(v.at)) }

// reveal shows a file in the file manager of the system.
func (w *Window) reveal(file string) {
	go func() { w.report("Show the file", w.showFile(revealed(file))) }()
}

// revealed returns what the file manager is asked for to show a path: the file itself, or
// the closest folder around it when that is safer. Wails selects only files and opens
// everything else, and macOS starts a folder such as "zorp.app" as a program. Wails also
// replaces what looks like a variable in a path, which leads to something else.
func revealed(full string) string {
	plain := func() bool { return os.ExpandEnv(full) == full }
	if info, err := os.Lstat(full); err == nil && info.Mode().IsRegular() && plain() {
		return full
	}
	for full != filepath.Dir(full) {
		full = filepath.Dir(full)
		if info, err := os.Lstat(full); err == nil && info.IsDir() && filepath.Ext(full) == "" && plain() {
			break
		}
	}
	return full
}

// goTo opens a file, and the folders around it. A hidden tab does it when it is shown.
func (v *filesTab) goTo(name string) {
	project := files.In(v.root)
	v.seeking.run(v.c, func(ctx context.Context) func() {
		name := project.Spelled(ctx, name)
		return func() {
			for folder := path.Dir(name); folder != "."; folder = path.Dir(folder) {
				v.opened[folder] = true
			}
			v.goal, v.wanted = name, name
			v.refresh()
		}
	})
}

// openInFiles turns the panel to a file of the project.
func (w *Window) openInFiles(name string) {
	for _, tab := range w.panel.tabs {
		if v, ok := tab.(*filesTab); ok {
			v.goTo(name)
			title, _ := v.label()
			w.report("Open the file", w.ui.SetTabsValue("panel-tabs", title))
			w.ui.FocusWidget("files-tree")
		}
	}
}

// fileText lets a screen reader read the open file.
type fileText struct {
	name    string
	content *fluidui.AccessibilityTextContent
}

func (t *fileText) set(name, text string) {
	content, err := fluidui.NewAccessibilityTextContent(text, nil)
	if err != nil {
		content = nil
	}
	t.name, t.content = name, content
}

// AccessibilityText implements [fluidui.AccessibilityTextSource].
func (t *fileText) AccessibilityText() fluidui.AccessibilityTextSnapshot {
	return fluidui.AccessibilityTextSnapshot{Value: t.content.Value(), Content: t.content, ReadOnly: true, Multiline: true}
}

// PerformAccessibilityTextRequest refuses, because the text can neither be selected nor
// changed.
func (t *fileText) PerformAccessibilityTextRequest(fluidui.AccessibilityRequest) bool { return false }
