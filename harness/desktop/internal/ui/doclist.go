package ui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	// someDocuments is how many documents the list shows until the user asks for more.
	someDocuments = 100
	// folderIndent is how much further right the documents of a folder or a project start.
	folderIndent = 18
)

// docList is the list of a [docsView].
type docList struct {
	// project is the folder whose documents are listed, or empty for those of all projects.
	project string
	// ready is unset while there is nothing to list documents of.
	ready bool
	// found is what was read last, and rows is what the list shows of it.
	found app.DocumentList
	rows  []docRow
	// collapsed has the projects and folders whose documents are hidden.
	collapsed map[docPlace]bool
	limit     int
	// menu is the menu that was opened last. The list waits until it closes, because a new
	// list would close it.
	menu    string
	listing latest
	// pageMenu is the document that the menu of the open page is for, with its folders.
	pageMenu docMenu

	searched, emptyTitle, emptyText *fluidui.Property[string]
	isEmpty, canAdd                 *fluidui.Property[bool]
}

func newDocList() docList {
	return docList{
		collapsed: map[docPlace]bool{}, limit: someDocuments,
		searched: fluidui.NewProperty(""), emptyTitle: fluidui.NewProperty(""), emptyText: fluidui.NewProperty(""),
		isEmpty: fluidui.NewProperty(false), canAdd: fluidui.NewProperty(false),
	}
}

// docPlace is a folder of a project, or the project itself if folder is empty.
type docPlace struct{ project, folder string }

// docRow is a line of the list: a project, a folder or a document, which has an ID.
type docRow struct {
	docPlace
	doc    app.Document
	name   string
	detail string
	indent float64
	// collapsed is for a project or a folder.
	collapsed bool
	folders   []string
}

// docMenu is what the menu of a document depends on.
type docMenu struct {
	doc     app.Document
	folders []string
}

func (v *docsView) listElement() fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			fluidui.Input().ID(v.name+"-search").Placeholder("Search the documents").AccessibleName("Search the documents").
				Grow(1).Basis(fluidui.Px(0)).BindValue(v.searched).OnChange(func(string) { v.w.ui.Post(v.search) }),
			iconButton(v.name+"-add", "Add files of the project", "file-plus", func() { v.w.addDocuments(v.project) }).BindVisible(v.canAdd),
			iconButton(v.name+"-new-folder", "New folder", "folder-plus", func() { v.w.askNewFolder(v.project) }).BindVisible(v.canAdd),
		).Gap(4).Align(fluidui.AlignCenter).NoShrink(),
		fluidui.FlexColumn(
			fluidui.Text("").BindText(v.emptyTitle).ID(v.name+"-empty").Weight(600),
			fluidui.Text("").BindText(v.emptyText).ID(v.name+"-empty-text").FontSize(13).Muted().TextAlign(fluidui.TextAlignCenter).MaxWidth(fluidui.Px(320)),
		).Center().Gap(8).Padding(24, 0, 24, 0).NoShrink().BindVisible(v.isEmpty),
		fillColumn(fluidui.NewScrollArea(fluidui.ScrollAreaProps{}, v.rowsElement()).ID(v.name+"-scroll")),
	).Gap(8)
}

// list shows the documents of another project, or of all projects if project is empty. Without
// ready it shows none.
func (v *docsView) list(project string, ready bool) {
	v.listing.stop()
	if project != v.project || !ready {
		v.found = app.DocumentList{}
		v.searched.Set("")
		v.limit = someDocuments
		clear(v.collapsed)
	}
	v.project, v.ready = project, ready
	v.canAdd.Set(ready && project != "")
	v.drawList()
}

// refresh reads the documents again if they are on the screen.
func (v *docsView) refresh() {
	if !v.ready || !v.onScreen {
		return
	}
	project := v.project
	v.listing.runIn(v.in, func(ctx context.Context) func() {
		found, err := app.Documents(ctx, project)
		return func() {
			if err != nil {
				v.w.report("Read the documents", err)
				return
			}
			v.found = found
			v.drawList()
			v.draw()
		}
	})
}

// search shows what fits the words that the user typed.
func (v *docsView) search() {
	v.limit = someDocuments
	v.drawList()
}

// listRows are the lines that the list has now. A search also looks into what is collapsed.
func (v *docsView) listRows() []docRow {
	searching := strings.TrimSpace(v.searched.Get()) != ""
	groups := v.found.Search(v.searched.Get()).Groups()
	var projects []string
	for _, group := range groups {
		if !slices.Contains(projects, group.Project) {
			projects = append(projects, group.Project)
		}
	}
	names := projectNames(projects)
	for i, project := range projects {
		if title := v.found.Chats[project]; title != "" {
			names[i] = app.NoProject + " · " + title
		}
	}
	now, left := time.Now(), v.limit
	var rows []docRow
	last := ""
	for _, group := range groups {
		indent := 0.0
		if v.project == "" {
			at := docPlace{project: group.Project}
			if group.Project != last {
				last = group.Project
				rows = append(rows, docRow{docPlace: at, name: names[slices.Index(projects, last)], collapsed: v.collapsed[at] && !searching})
			}
			if v.collapsed[at] && !searching {
				continue
			}
			indent = folderIndent
		}
		if group.Folder != "" {
			at := docPlace{group.Project, group.Folder}
			hidden := v.collapsed[at] && !searching
			rows = append(rows, docRow{docPlace: at, name: group.Folder, detail: countOf(len(group.Documents)), indent: indent, collapsed: hidden})
			if hidden {
				continue
			}
			indent += folderIndent
		}
		for _, d := range group.Documents[:min(len(group.Documents), left)] {
			detail := strings.Join(slices.DeleteFunc([]string{d.What(), app.Ago(d.Shown, now)}, func(part string) bool { return part == "" }), " · ")
			rows = append(rows, docRow{docPlace: docPlace{group.Project, group.Folder}, doc: d, name: d.Name(), detail: detail, indent: indent, folders: v.found.Folders[group.Project]})
			left--
		}
	}
	return rows
}

func countOf(documents int) string {
	switch documents {
	case 0:
		return "empty"
	case 1:
		return "1 document"
	}
	return fmt.Sprintf("%d documents", documents)
}

// drawList makes the list again if it changed. The focus stays where it is.
func (v *docsView) drawList() {
	v.sayEmpty()
	ui := v.w.ui
	if ui == nil {
		return
	}
	rows := v.listRows()
	if reflect.DeepEqual(rows, v.rows) || ui.SelectOpen(v.menu) {
		return
	}
	v.rows = rows
	focused := ui.Focused()
	v.w.report("Show the documents", ui.RemoveTree(v.name+"-rows"))
	v.w.report("Show the documents", ui.AddChildTree(v.name+"-scroll", v.rowsElement()))
	forgetRemoved(ui)
	if _, ok := ui.Lookup(focused); ok && focused != ui.Focused() {
		ui.RestoreFocus(focused)
	}
}

// sayEmpty says why there is no list.
func (v *docsView) sayEmpty() {
	any, words := len(v.found.Documents) > 0, strings.TrimSpace(v.searched.Get())
	title, text := "No documents yet", "Mock-ups and files that the model shows you appear here, for every session of the project. Ask for a mock-up of a screen or for a document, or add a file of the project."
	switch {
	case !v.ready:
		title, text = "No project is open", "Open a project to see its documents."
	case any && words != "":
		any = len(v.found.Search(words).Documents) > 0
		title, text = "Nothing fits", "No document has “"+words+"” in its name, its folder or its project."
	case v.project == "":
		text = "Mock-ups and files that a model shows you appear here, for all your projects. Open a project and ask for a mock-up of a screen or for a document."
	}
	v.emptyTitle.Set(title)
	v.emptyText.Set(text)
	v.isEmpty.Set(!any)
}

func (v *docsView) rowsElement() fluidui.Element {
	var rows []fluidui.Element
	shown := 0
	for i, row := range v.rows {
		if row.doc.ID != "" {
			shown++
			rows = append(rows, v.docRow(row))
			continue
		}
		rows = append(rows, v.placeRow(i, row))
	}
	if shown == v.limit {
		more := fluidui.Button("Show more").ID(v.name + "-more").AccessibleName("Show more documents").Variant(fluidui.Ghost).Tone(fluidui.ToneMuted).Small().
			OnClick(func() {
				v.limit += someDocuments
				v.w.ui.Post(v.drawList)
			})
		rows = append(rows, fluidui.FlexRow(more).NoShrink())
	}
	return fluidui.FlexColumn(rows...).ID(v.name+"-rows").Fluid().Gap(2).Padding(0, 10, 0, 0)
}

// documentIcon is the icon of a document in the list.
func documentIcon(d app.Document) string {
	if d.Missing() {
		return "file-x"
	}
	switch d.Kind {
	case app.DocumentHTML:
		return "app-window"
	case app.DocumentMarkdown, app.DocumentWord, app.DocumentPDF:
		return "file-text"
	case app.DocumentPicture:
		return "image"
	case app.DocumentMedia:
		return "film"
	case app.DocumentText:
		return "file-code"
	}
	return "file"
}

// docRow is the line of a document: a button that opens it, what it is, and its menu.
func (v *docsView) docRow(row docRow) fluidui.Element {
	d := row.doc
	open := fluidui.Button(shownName(row.name)).Icon(documentIcon(d)).ID(v.name + "-open-" + d.ID).AccessibleName("Open " + row.name + ", " + row.detail).
		WithTooltip(shownName(d.Path)).Variant(fluidui.Ghost).Small().Weight(400).Grow(1).Basis(fluidui.Px(0)).OnClick(func() { v.open(d) })
	open.Widget.LabelStart = true
	actions := v.w.documentActions(d, row.folders)
	return v.menuRow("doc-"+d.ID, "document "+row.name, actions, row.indent, open, fluidui.Text(row.detail).FontSize(12).Muted().NoShrink())
}

// placeRow is the line of a project or a folder: a button that hides or shows its documents,
// and its menu.
func (v *docsView) placeRow(i int, row docRow) fluidui.Element {
	kind, icon, now, weight := "folder", "folder-open", "expanded", 500
	if row.collapsed {
		icon, now = "folder", "collapsed"
	}
	actions := v.w.folderActions(row.docPlace)
	if row.folder == "" {
		kind, icon, weight = "project", "chevron-down", 600
		if row.collapsed {
			icon = "chevron-right"
		}
		actions = v.w.projectActions(row.project)
	}
	toggle := fluidui.Button(shownName(row.name)).Icon(icon).ID(fmt.Sprintf("%s-place-%d", v.name, i)).AccessibleName("The " + kind + " " + row.name + ", now " + now).
		Variant(fluidui.Ghost).Small().Weight(weight).Grow(1).Basis(fluidui.Px(0)).OnClick(func() {
		v.collapsed[row.docPlace] = !row.collapsed
		v.w.ui.Post(v.drawList)
	})
	toggle.Widget.LabelStart = true
	if row.folder == "" {
		toggle = toggle.WithTooltip(row.project)
	}
	return v.menuRow(fmt.Sprintf("place-%d", i), kind+" "+row.name, actions, row.indent, toggle, fluidui.Text(row.detail).FontSize(12).Muted().NoShrink())
}

// menuRow is a line with a menu, which a right click opens, too. what is what the menu is for.
func (v *docsView) menuRow(id, what string, actions []menuAction, indent float64, content ...fluidui.Element) fluidui.Element {
	menu := actionMenu(actions)
	button := v.keepOpen(v.name+"-menu-"+id, fluidui.NewDropdownMenu("", menu)).AccessibleName("Actions for the " + what).
		WithTooltip("Actions").Icon("ellipsis").Variant(fluidui.Ghost).Width(fluidui.Px(menuWidth)).NoShrink()
	area := v.name + "-area-" + id
	row := fluidui.FlexRow(append(content, button)...).Align(fluidui.AlignCenter).Gap(6).NoShrink().Padding(0, 0, 0, indent)
	return v.keepOpen(area, actionArea(area, menu, row.Fluid()))
}

// keepOpen gives a menu its ID, and makes the list wait while it is open.
func (v *docsView) keepOpen(id string, menu fluidui.Element) fluidui.Element {
	return menu.ID(id).OnOpenChange(func(open bool) {
		if open {
			v.menu = id
			return
		}
		v.w.ui.Post(v.drawList)
	})
}

// drawPageMenu makes the menu of the open page if it changed.
func (v *docsView) drawPageMenu(d app.Document) {
	next := docMenu{doc: d, folders: v.found.Folders[d.Project]}
	id := v.name + "-page-menu"
	_, exists := v.w.ui.Lookup(id)
	if exists && (reflect.DeepEqual(next, v.pageMenu) || v.w.ui.SelectOpen(id)) {
		return
	}
	v.pageMenu = next
	if exists {
		v.w.report("Show the document", v.w.ui.RemoveTree(id))
		forgetRemoved(v.w.ui)
	}
	v.w.report("Show the document", v.w.ui.AddChildTree(id+"-holder", fluidui.NewDropdownMenu("", actionMenu(v.w.documentActions(d, next.folders))).ID(id).
		AccessibleName("Actions for the open document").WithTooltip("Actions").Icon("ellipsis").Variant(fluidui.Ghost).Width(fluidui.Px(menuWidth)).NoShrink()))
}

// menuAction is an entry of a menu. One with more entries only opens those.
type menuAction struct {
	label   string
	icon    lucide.Icon
	variant fluidui.Variant
	do      func()
	more    []menuAction
}

// actionMenu is a menu that runs actions.
func actionMenu(actions []menuAction) fluidui.DropdownMenuProps {
	does := map[string]func(){}
	var options func([]menuAction) []fluidui.SelectOption
	options = func(actions []menuAction) []fluidui.SelectOption {
		var out []fluidui.SelectOption
		for _, action := range actions {
			value := fmt.Sprintf("action-%d", len(does))
			does[value] = action.do
			out = append(out, fluidui.SelectOption{
				Value: value, Label: action.label, Icons: fluidui.IconSlots{Leading: action.icon}, Variant: action.variant, Children: options(action.more),
			})
		}
		return out
	}
	return fluidui.DropdownMenuProps{Options: options(actions), OnAction: func(value string) {
		if do := does[value]; do != nil {
			do()
		}
	}}
}

// documentActions are what the user can do with a document. folders are those of its project.
// A file that is not in the list has no ID, and can only be opened.
func (w *Window) documentActions(d app.Document, folders []string) []menuAction {
	var actions []menuAction
	if !d.Missing() {
		actions = append(actions,
			menuAction{label: "Open in its default app", icon: lucide.ExternalLink, do: func() { w.openInProgram(d.File) }},
			menuAction{label: "Show in folder", icon: lucide.FolderOpen, do: func() { w.reveal(d.File) }},
			menuAction{label: "Copy the path", icon: lucide.Copy, do: func() { w.copy(d.File) }})
	}
	if d.ID == "" {
		return actions
	}
	if !d.Missing() {
		for _, format := range app.ExportFormats(d.Kind) {
			actions = append(actions, menuAction{label: "Export as " + format.Name() + "…", icon: lucide.Download, do: func() { w.exportDocument(d, format) }})
		}
	}
	move := func(folder string) func() {
		return func() {
			w.changeDocuments("Move the document", func(ctx context.Context) error { return app.MoveDocument(ctx, d.ID, folder) })
		}
	}
	var places []menuAction
	for _, folder := range folders {
		if folder != d.Folder {
			places = append(places, menuAction{label: folder, icon: lucide.Folder, do: move(folder)})
		}
	}
	if d.Folder != "" {
		places = append(places, menuAction{label: "No folder", icon: lucide.X, do: move("")})
	}
	places = append(places, menuAction{label: "New folder…", icon: lucide.FolderPlus, do: func() {
		w.askText("Move “"+d.Name()+"” to a new folder", "Name of the folder", "", "Move", func(name string) {
			if name != "" {
				move(name)()
			}
		})
	}})
	return append(actions,
		menuAction{label: "Rename…", icon: lucide.Pencil, do: func() {
			w.askText("Rename the document", "Name of the document", d.Name(), "Rename", func(name string) {
				w.changeDocuments("Rename the document", func(ctx context.Context) error { return app.RenameDocument(ctx, d.ID, name) })
			})
		}},
		menuAction{label: "Move to a folder", icon: lucide.FolderInput, more: places},
		menuAction{label: "Remove…", icon: lucide.Trash, variant: fluidui.Destructive, do: func() { w.askRemoveDocument(d) }})
}

func (w *Window) folderActions(at docPlace) []menuAction {
	return []menuAction{
		{label: "Rename…", icon: lucide.Pencil, do: func() {
			w.askText("Rename the folder", "Name of the folder", at.folder, "Rename", func(name string) {
				w.changeDocuments("Rename the folder", func(ctx context.Context) error { return app.RenameDocumentFolder(ctx, at.project, at.folder, name) })
			})
		}},
		{label: "Remove the folder", icon: lucide.FolderX, do: func() {
			w.changeDocuments("Remove the folder", func(ctx context.Context) error { return app.RemoveDocumentFolder(ctx, at.project, at.folder) })
		}},
	}
}

func (w *Window) projectActions(project string) []menuAction {
	return []menuAction{
		{label: "Open the project", icon: lucide.FolderOpen, do: func() { w.openProject(project) }},
		{label: "Add files…", icon: lucide.FilePlus, do: func() { w.addDocuments(project) }},
		{label: "New folder…", icon: lucide.FolderPlus, do: func() { w.askNewFolder(project) }},
	}
}

// changeDocuments changes the documents away from the UI thread, and shows them again. action
// says what it does, for an error message.
func (w *Window) changeDocuments(action string, do func(context.Context) error) {
	w.closing.Go(func() {
		w.report(action, do(w.ctx))
		w.ui.Post(w.refreshDocuments)
	})
}

// refreshDocuments reads every list of documents on the screen again.
func (w *Window) refreshDocuments() {
	for _, v := range w.docsViews() {
		v.refresh()
	}
}

func (w *Window) docsViews() []*docsView {
	views := []*docsView{w.documents.docsView}
	for _, tab := range w.panel.tabs {
		if v, ok := tab.(*docsTab); ok {
			views = append(views, v.docsView)
		}
	}
	return views
}

func (w *Window) askNewFolder(project string) {
	w.askText("New folder", "Name of the folder", "", "Make the folder", func(name string) {
		w.changeDocuments("Make the folder", func(ctx context.Context) error { return app.AddDocumentFolder(ctx, project, name) })
	})
}

func (w *Window) askRemoveDocument(d app.Document) {
	w.ask("Remove this document?", "“"+d.Name()+"”\n\n"+d.DescribeRemoval(),
		choice{label: "Keep it"},
		choice{label: "Remove", variant: fluidui.Destructive, do: func() {
			w.closing.Go(func() {
				err := app.RemoveDocument(w.ctx, d.ID)
				w.report("Remove the document", err)
				w.ui.Post(func() {
					for _, v := range w.docsViews() {
						if err == nil && d.ShownAs(v.page, v.project) {
							v.showList()
						}
					}
					w.refreshDocuments()
				})
			})
		}})
}

// addDocuments lets the user pick files of a project in the dialog of the system.
func (w *Window) addDocuments(project string) {
	w.closing.Go(func() {
		picked, err := w.pickDocuments(project)
		problems := []error{err}
		for _, file := range picked {
			if _, err := app.AddDocument(w.ctx, project, file); err != nil {
				problems = append(problems, fmt.Errorf("%s: %w", filepath.Base(file), err))
			}
		}
		w.report("Add documents", errors.Join(problems...))
		w.ui.Post(w.refreshDocuments)
	})
}

// exportDocument writes a document into a file of another type, where the user wants it.
func (w *Window) exportDocument(d app.Document, format app.ExportFormat) {
	tell := func(text string) {
		w.ui.Post(func() {
			for _, v := range w.docsViews() {
				if v.onScreen {
					v.notice.say(text, false)
				}
			}
		})
	}
	w.closing.Go(func() {
		file, err := w.saveFile(d.ExportName(format))
		if err != nil {
			w.report("Export the document", err)
			return
		}
		if file == "" {
			return
		}
		if extension := "." + string(format); !strings.EqualFold(filepath.Ext(file), extension) {
			file += extension
		}
		tell("Exporting “" + d.Name() + "”…")
		if err := app.ExportDocument(w.ctx, d.ID, file); err != nil {
			tell("")
			w.report("Export the document", err)
			return
		}
		tell("Saved as " + file)
	})
}
