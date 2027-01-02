package ui

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/desktop/internal/files"
	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	// maxDoc is the size of the largest Markdown file that is drawn, because the window
	// waits until all of it is measured.
	maxDoc = 1 << 20
	// docCheck is how often an open file that the window draws itself is compared.
	docCheck = 500 * time.Millisecond
)

// documentOpener opens documents: a session those of its project, and [app.DocumentViewer]
// those of any project.
type documentOpener interface {
	OpenDocument(ctx context.Context, d app.Document) (app.PreviewOpened, error)
	OpenNear(page app.PreviewOpened, name string) (app.PreviewOpened, error)
}

// docsView lists documents and shows one of them in the place of the list. The [docsTab] has
// one for the project of the open session, and the [documentsView] one for all projects.
//
// The window draws Markdown and PDF files itself. A page of HTML is untrusted and has a web
// view, with the same rules as in the [browserTab]. That also shows the other types, and a card
// takes the place of what muxon can't show.
type docsView struct {
	w *Window
	// name starts the IDs of the widgets.
	name string
	// from opens the documents, and is nil when there is nothing to open. in is what the work
	// for them belongs to.
	from     documentOpener
	in       scope
	onScreen bool

	docList

	// pages are what was shown here, and page is the open one, with an address that works. Its
	// path is empty while the list is on the screen.
	pages state.Pages
	page  app.PreviewOpened
	// opening is the work of opening a document from the list.
	opening latest

	view *webView
	// text draws the Markdown file textOf, in the widget textID, and pdf the PDF file pdfOf.
	// made counts these widgets.
	text                  *fluidui.MarkdownView
	textID, textOf, pdfOf string
	pdf                   *fluidui.PDFViewer
	made                  int
	// reading is the work of reading that file, and watching waits until it changes.
	reading, watching latest

	title, about                                 *fluidui.Property[string]
	notice                                       notice
	hasPage, hasList, hasText, hasPDF, hasCard   *fluidui.Property[bool]
	hasBack, hasNext, isForBrowser, isForProgram *fluidui.Property[bool]
	// inFiles shows a file that is code, or a folder, in the Files tab. It returns false if that
	// tab does not have it.
	inFiles func(file string) bool
}

func newDocsView(w *Window, name string) *docsView {
	flag := func() *fluidui.Property[bool] { return fluidui.NewProperty(false) }
	v := &docsView{
		w: w, name: name, docList: newDocList(), title: fluidui.NewProperty(""), about: fluidui.NewProperty(""), notice: newNotice(),
		hasPage: flag(), hasList: fluidui.NewProperty(true), hasText: flag(), hasPDF: flag(), hasCard: flag(),
		hasBack: flag(), hasNext: flag(), isForBrowser: flag(), isForProgram: flag(),
	}
	v.view = newWebView(w, name+"-page", v.failed)
	return v
}

// fillColumn makes an element take the room that is left in a column.
func fillColumn(e fluidui.Element) fluidui.Element {
	return e.Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0))
}

// iconButton is a small button without a text, which name explains.
func iconButton(id, name, icon string, do func()) fluidui.Element {
	return fluidui.Button("").Icon(icon).ID(id).AccessibleName(name).WithTooltip(name).Variant(fluidui.Ghost).Small().NoShrink().OnClick(do)
}

func (v *docsView) element() fluidui.Element {
	return fillColumn(fluidui.FlexColumn(
		fluidui.FlexRow(
			iconButton(v.name+"-list", "Back to the list of documents", "list", v.showList),
			iconButton(v.name+"-back", "Previous page", "arrow-left", func() { v.step(-1) }).BindEnabled(v.hasBack),
			iconButton(v.name+"-next", "Next page", "arrow-right", func() { v.step(1) }).BindEnabled(v.hasNext),
			fluidui.Text("").BindText(v.title).ID(v.name+"-title").FontSize(13).Weight(600).Truncate().Grow(1).Basis(fluidui.Px(0)),
			iconButton(v.name+"-load", "Load the page again", "rotate-cw", v.load),
			iconButton(v.name+"-outside", "Open in your browser", "external-link", v.openOutside).BindVisible(v.isForBrowser),
			iconButton(v.name+"-program", "Open in its default app", "external-link", v.openInProgram).BindVisible(v.isForProgram),
			fluidui.FlexRow().ID(v.name+"-page-menu-holder").NoShrink(),
		).Gap(4).Align(fluidui.AlignCenter).NoShrink().BindVisible(v.hasPage),
		v.notice.element(v.name, v.load),
		fillColumn(v.listElement()).BindVisible(v.hasList),
		fillColumn(fluidui.FlexColumn(
			v.view.element(),
			fillColumn(fluidui.FlexColumn().ID(v.name+"-text")).BindVisible(v.hasText),
			fillColumn(fluidui.FlexColumn().ID(v.name+"-pdf")).BindVisible(v.hasPDF),
			fillColumn(v.card()).BindVisible(v.hasCard),
		)).BindVisible(v.hasPage),
	).ID(v.name)).Gap(8)
}

// card takes the place of a file that muxon can't show.
func (v *docsView) card() fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.Text("muxon can't show this type of file").Weight(600),
		fluidui.Text("").BindText(v.about).ID(v.name+"-about").FontSize(13).Muted().TextAlign(fluidui.TextAlignCenter).MaxWidth(fluidui.Px(320)),
		fluidui.FlexRow(
			fluidui.Button("Open in its default app").Icon("external-link").ID(v.name+"-card-program").Small().OnClick(v.openInProgram),
			fluidui.Button("Show in folder").Icon("folder-open").ID(v.name+"-card-reveal").Variant(fluidui.Outline).Small().
				OnClick(func() { v.w.reveal(v.page.File) }),
		).Gap(8),
	).Center().Gap(12)
}

func (v *docsView) shown() {
	v.onScreen = true
	v.refresh()
	v.load()
}

func (v *docsView) hidden() {
	v.onScreen = false
	v.view.rest()
	v.stop()
}

func (v *docsView) stop() {
	v.opening.stop()
	v.reading.stop()
	v.watching.stop()
}

// reset forgets every page, because the addresses of the last session no longer lead anywhere.
func (v *docsView) reset(from documentOpener, in scope) {
	v.stop()
	v.view.remove()
	v.removeText()
	v.removePDF()
	v.from, v.in = from, in
	v.pages, v.page = state.Pages{}, app.PreviewOpened{}
}

// show goes to a page. If the user did not ask for it, a page that is there already stays as
// it is, because it loads again by itself.
func (v *docsView) show(page app.PreviewOpened, asked bool) {
	same := page.File == v.page.File
	v.opening.stop()
	v.pages.Show(page)
	v.page = page
	if asked || !same || v.notice.canRetry.Get() {
		v.load()
	}
}

// showList goes back to the list.
func (v *docsView) showList() {
	v.stop()
	v.view.leave()
	v.page = app.PreviewOpened{}
	v.notice.say("", false)
	v.draw()
	v.refresh()
	v.w.ui.Post(func() {
		if v.hasList.Get() && v.w.asking == 0 {
			v.w.report("Focus", v.w.ui.Focus(v.name+"-search"))
		}
	})
}

// open shows a document of the list.
func (v *docsView) open(d app.Document) {
	from := v.from
	v.opening.runIn(v.in, func(ctx context.Context) func() {
		page, err := from.OpenDocument(ctx, d)
		return func() {
			if err != nil {
				v.notice.say("“"+d.Name()+"” did not open: "+sentence(err.Error()), false)
				v.refresh()
				return
			}
			v.show(page, true)
		}
	})
}

func (v *docsView) step(steps int) {
	if page, ok := v.pages.Beside(steps); ok {
		v.near(page, page.Path, func(page app.PreviewOpened, err error) {
			if err != nil {
				v.w.report("Show the page", err)
				return
			}
			v.show(page, true)
		})
	}
}

// near opens a file in the folder of page away from the UI thread, unless the user wants another
// page by then.
func (v *docsView) near(page app.PreviewOpened, name string, then func(app.PreviewOpened, error)) {
	from := v.from
	v.opening.runIn(v.in, func(context.Context) func() {
		found, err := from.OpenNear(page, name)
		return func() { then(found, err) }
	})
}

// load loads the open page, also if it is there already.
func (v *docsView) load() {
	v.reading.stop()
	v.watching.stop()
	v.notice.say("", false)
	v.draw()
	if v.page.Path == "" || !v.onScreen {
		return
	}
	switch {
	case v.page.Kind == app.DocumentMarkdown:
		v.view.leave()
		v.readText()
		return
	case v.page.Kind == app.DocumentPDF:
		v.view.leave()
		v.readPDF()
		return
	case !v.page.Kind.HasPage():
		v.view.leave()
		return
	}
	address, err := state.ParseAddress(v.page.URL)
	if err != nil {
		v.w.report("Show the page", err)
		return
	}
	v.view.open(address.String(), address.Origins())
}

// draw shows what the page is called, and where the user can go from here.
func (v *docsView) draw() {
	open := v.page.Path != ""
	kind := v.page.Kind
	current := v.current()
	v.title.Set(shownName(current.Name()))
	v.about.Set(breakLong(shownName(v.page.Path), pageColumns))
	v.hasPage.Set(open)
	v.hasList.Set(!open)
	v.hasText.Set(kind == app.DocumentMarkdown && v.page.File == v.textOf)
	v.hasPDF.Set(kind == app.DocumentPDF && v.page.File == v.pdfOf)
	v.hasCard.Set(open && kind != app.DocumentPDF && !kind.HasPage())
	v.isForBrowser.Set(open && kind.HasPage())
	v.isForProgram.Set(open && !kind.HasPage())
	has := func(steps int) bool {
		_, ok := v.pages.Beside(steps)
		return ok
	}
	v.hasBack.Set(has(-1))
	v.hasNext.Set(has(1))
	v.drawPageMenu(current)
}

// current is the document that the page shows. It has no ID if the page is not in the list,
// such as one that a link led to.
func (v *docsView) current() app.Document {
	for _, d := range v.found.Documents {
		if d.ShownAs(v.page, v.project) {
			d.File = v.page.File
			return d
		}
	}
	return app.Document{Path: v.page.Path, File: v.page.File, Kind: v.page.Kind}
}

// readFile reads a file that the window draws itself, and reads it again when it changes.
// present shows what read returned.
func (v *docsView) readFile(read func(project files.Project, name string) (present func())) {
	name, project := v.page.Path, files.In(v.page.Root())
	v.reading.runIn(v.in, func(context.Context) func() {
		before := project.Stamp(name)
		present := read(project, name)
		return func() {
			present()
			v.watching.runIn(v.in, func(ctx context.Context) func() {
				for project.Stamp(name) == before {
					select {
					case <-ctx.Done():
						return func() {}
					case <-time.After(docCheck):
					}
				}
				return func() { v.readFile(read) }
			})
		}
	})
}

func (v *docsView) readText() {
	file := v.page.File
	v.readFile(func(project files.Project, name string) func() {
		content, err := project.File(name)
		return func() { v.presentText(file, content.Text, err) }
	})
}

// presentText shows the text of a Markdown file. The same file stays where the user scrolled
// it.
func (v *docsView) presentText(file, text string, err error) {
	switch {
	case err != nil:
		v.notice.say(files.Reason(err), true)
	case strings.TrimSpace(text) == "":
		v.notice.say("This file is empty.", false)
	case len(text) > maxDoc:
		text = ""
		v.notice.say(fmt.Sprintf("This file is larger than %d MB, which is too large to show here. The button above shows it in your own browser.", maxDoc>>20), false)
	default:
		v.notice.say("", false)
	}
	if file != v.textOf {
		v.replaceText(file, text)
	} else if text != v.text.Text() {
		x, y := v.text.Root().ScrollX, v.text.Root().ScrollY
		v.w.report("Show the document", v.text.SetText(text))
		v.w.ui.Post(func() {
			if file == v.textOf {
				v.w.report("Show the document", v.w.ui.ScrollTo(v.textID, x, y))
			}
		})
	}
	v.draw()
}

// replaceText makes another view, because the folder of the pictures can't be changed.
func (v *docsView) replaceText(file, text string) {
	v.removeText()
	v.made++
	id := fmt.Sprintf("%s-text-%d", v.name, v.made)
	err := v.w.ui.AddChildTree(v.name+"-text", fluidui.NewMarkdownView(fluidui.MarkdownViewOptions{
		Text: text, OnLink: v.follows, Images: fluidui.MarkdownImageOptions{BaseDir: filepath.Dir(file)},
		Flex: &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)},
	}).ID(id).Into(&v.text))
	if err != nil {
		v.w.report("Show the document", err)
		return
	}
	v.textID, v.textOf = id, file
}

func (v *docsView) removeText() {
	if v.textID == "" {
		return
	}
	v.w.report("Close the document", v.w.ui.RemoveTree(v.textID))
	forgetRemoved(v.w.ui)
	v.text, v.textID, v.textOf = nil, "", ""
}

func (v *docsView) readPDF() {
	file := v.page.File
	v.made++
	id := fmt.Sprintf("%s-pdf-%d", v.name, v.made)
	v.readFile(func(files.Project, string) func() {
		content, err := os.ReadFile(file)
		if err != nil {
			return func() { v.presentPDF(file, nil, errors.New("the file can't be read")) }
		}
		viewer, err := fluidui.NewPDFViewerFromBytes(id, content, fluidui.PDFViewerProps{FitWidth: true, Label: path.Base(filepath.ToSlash(file))})
		return func() { v.presentPDF(file, viewer, err) }
	})
}

// presentPDF shows a PDF file. When the file changed, it stays at the same page.
func (v *docsView) presentPDF(file string, viewer *fluidui.PDFViewer, err error) {
	if err != nil {
		v.removePDF()
		v.notice.say("muxon can't show this PDF: "+sentence(strings.TrimPrefix(err.Error(), "pdf: "))+"\nThe button above opens it in its default app.", true)
		v.draw()
		return
	}
	v.notice.say("", false)
	if file == v.pdfOf {
		viewer.SetPage(v.pdf.Page())
	}
	v.removePDF()
	if err := v.w.ui.AddChildTree(v.name+"-pdf", fillColumn(viewer.Element)); err != nil {
		v.w.report("Show the document", err)
		return
	}
	v.pdf, v.pdfOf = viewer, file
	v.draw()
}

func (v *docsView) removePDF() {
	if v.pdf == nil {
		return
	}
	v.w.report("Close the document", v.w.ui.RemoveTree(v.pdf.Root().ID))
	forgetRemoved(v.w.ui)
	v.pdf, v.pdfOf = nil, ""
}

// follows opens a link in a Markdown file: a web address in the browser of the user, and
// another file here if it is something to look at.
func (v *docsView) follows(link string) {
	to, err := url.Parse(link)
	if err != nil || to.Scheme != "" || to.Host != "" {
		v.w.openLink(link)
		return
	}
	if to.Path == "" {
		v.notice.say("muxon can't jump to a heading here. The button above shows the file in your own browser.", false)
		return
	}
	file := path.Join(path.Dir(v.page.Path), to.Path)
	if !filepath.IsLocal(filepath.FromSlash(file)) {
		v.notice.say("This link leads out of the project, so muxon does not follow it.", false)
		return
	}
	v.near(v.page, file, func(page app.PreviewOpened, err error) {
		if (err != nil || page.Kind == app.DocumentText) && v.inFiles != nil && v.inFiles(file) {
			return
		}
		if err != nil {
			v.notice.say("This link leads to nothing that muxon can open: "+shownName(file), false)
			return
		}
		v.show(page, true)
	})
}

// failed says why the system does not show the page.
func (v *docsView) failed(err error) {
	if v.page.Path == "" || v.page.Kind == app.DocumentMarkdown || !v.page.Kind.HasPage() {
		return
	}
	v.notice.say("This page did not load: "+strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")+".\nThe button above shows it in your own browser.", true)
}

// openOutside opens the page in the browser of the user. An error is not logged, because it
// can hold the address.
func (v *docsView) openOutside() {
	if err := v.w.openURL(v.page.URL); err != nil {
		v.notice.say("Your browser did not open: "+err.Error(), false)
	}
}

func (v *docsView) openInProgram() { v.w.openInProgram(v.page.File) }

// openInProgram opens a file in the program that the user has for it.
func (w *Window) openInProgram(file string) {
	go func() { w.report("Open in the default app", w.openProgram(file)) }()
}

// docsTab is the [docsView] for the project of the open session. All sessions of a project
// share its documents.
type docsTab struct {
	*docsView
	// c is the open session, or nil. unfollow ends the events from it.
	c        *chatView
	unfollow func()
}

func newDocsTab(w *Window) *docsTab {
	return &docsTab{docsView: newDocsView(w, "docs"), unfollow: func() {}}
}

func (v *docsTab) label() (string, lucide.Icon) { return "Docs", lucide.BookOpen }

// close ends the events. The web view closes with the window, and the work with the chat.
func (v *docsTab) close() { v.unfollow() }

// follow shows the page that c showed last, or the documents of its project.
func (v *docsTab) follow(c *chatView) {
	if c == v.c {
		return
	}
	v.unfollow()
	v.c, v.unfollow = c, func() {}
	if c == nil {
		v.reset(nil, v.w.scope())
		v.list("", false)
		v.load()
		return
	}
	v.reset(c.session, c.scope())
	v.list(c.session.DocumentsFolder(), true)
	v.inFiles = func(file string) bool {
		if !c.session.InWorkspace(v.page) {
			return false
		}
		v.w.openInFiles(file)
		return true
	}
	_, v.unfollow = c.session.Subscribe(func(ev app.Event) {
		switch ev.(type) {
		case app.GoalFinished, app.PreviewOpened:
			c.post(v.refresh)
		}
	})
	v.refresh()
	v.load()
	v.opening.run(c, func(context.Context) func() {
		page, ok := c.session.LastPreview()
		return func() {
			if ok {
				v.show(page, false)
			}
		}
	})
}

// showPage turns the panel to a page of the open session. asked says that the user wants to
// see it now.
func (w *Window) showPage(page app.PreviewOpened, asked bool) {
	for _, tab := range w.panel.tabs {
		if v, ok := tab.(*docsTab); ok {
			v.show(page, asked)
			w.panel.bring(v, asked)
		}
	}
}
