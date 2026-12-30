package ui

import (
	"context"
	"fmt"
	"net/url"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/files"
	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

const (
	// maxDoc is the size of the largest Markdown file that is drawn, because the window
	// waits until all of it is measured.
	maxDoc = 1 << 20
	// docCheck is how often an open Markdown file is compared.
	docCheck = 500 * time.Millisecond
)

// docsTab shows what the model shows to the user: HTML pages such as mock-ups, and Markdown
// files such as the design file. Markdown is drawn like the chat. A page of HTML is untrusted
// and has a web view, with the same rules as in the [browserTab].
type docsTab struct {
	w        *Window
	onScreen bool

	// c is the open session, or nil. pages are what it showed, and page is the current one
	// with an address that works. Its path is empty when there is none.
	c     *chatView
	pages state.Pages
	page  app.PreviewOpened

	view *webView
	// text draws the Markdown file textOf, in the widget textID. made counts these widgets.
	text           *fluidui.MarkdownView
	textID, textOf string
	made           int
	// reading is the work of reading that file, and watching waits until it changes.
	reading, watching latest

	title                                       *fluidui.Property[string]
	notice                                      notice
	hasPage, isEmpty, hasText, hasBack, hasNext *fluidui.Property[bool]
}

func newDocsTab(w *Window) *docsTab {
	flag := func() *fluidui.Property[bool] { return fluidui.NewProperty(false) }
	v := &docsTab{
		w: w, title: fluidui.NewProperty(""), notice: newNotice(), isEmpty: fluidui.NewProperty(true),
		hasPage: flag(), hasText: flag(), hasBack: flag(), hasNext: flag(),
	}
	v.view = newWebView(w, "docs-page", v.failed)
	return v
}

func (v *docsTab) label() (string, lucide.Icon) { return "Docs", lucide.BookOpen }

func (v *docsTab) element() fluidui.Element {
	icon := func(id, name, icon string, do func()) fluidui.Element {
		return fluidui.Button("").Icon(icon).ID(id).AccessibleName(name).WithTooltip(name).Variant(fluidui.Ghost).Small().NoShrink().OnClick(do)
	}
	fill := func(e fluidui.Element) fluidui.Element {
		return e.Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0))
	}
	return fill(fluidui.FlexColumn(
		fluidui.FlexRow(
			icon("docs-back", "Previous page", "arrow-left", func() { v.step(-1) }).BindEnabled(v.hasBack),
			icon("docs-next", "Next page", "arrow-right", func() { v.step(1) }).BindEnabled(v.hasNext),
			fluidui.Text("").BindText(v.title).ID("docs-title").FontSize(13).Weight(600).Truncate().Grow(1).Basis(fluidui.Px(0)),
			icon("docs-load", "Load the page again", "rotate-cw", v.load),
			icon("docs-outside", "Open in your browser", "external-link", v.openOutside),
		).Gap(4).Align(fluidui.AlignCenter).NoShrink().BindVisible(v.hasPage),
		v.notice.element("docs", v.load),
		fill(fluidui.FlexColumn(
			fluidui.Text("Nothing to show yet").Weight(600),
			fluidui.Text("Pages and documents that the model shows you appear here. Ask for a mock-up of a screen, or for a file that says how your project looks.").
				FontSize(13).Muted().TextAlign(fluidui.TextAlignCenter).MaxWidth(fluidui.Px(320)),
		).Center().Gap(8)).BindVisible(v.isEmpty),
		fill(fluidui.FlexColumn(
			v.view.element(),
			fill(fluidui.FlexColumn().ID("docs-text")).BindVisible(v.hasText),
		)).BindVisible(v.hasPage),
	).ID("docs")).Gap(8)
}

func (v *docsTab) shown() {
	v.onScreen = true
	v.load()
}

func (v *docsTab) hidden() {
	v.onScreen = false
	v.view.rest()
	v.stop()
}

// close has nothing to do: the web view closes with the window, and the work with the chat.
func (v *docsTab) close() {}

func (v *docsTab) stop() {
	v.reading.stop()
	v.watching.stop()
}

// follow shows the page that c showed last. The addresses of the session before it no longer
// lead anywhere.
func (v *docsTab) follow(c *chatView) {
	if c == v.c {
		return
	}
	v.stop()
	v.view.remove()
	v.removeText()
	v.c, v.pages, v.page = c, state.Pages{}, app.PreviewOpened{}
	if c != nil {
		if page, ok := c.session.LastPreview(); ok {
			v.pages.Show(page.Path)
			v.page = page
		}
	}
	v.load()
}

// show goes to a page of the session. If the user did not ask for it, a page that is there
// already stays as it is, because it loads again by itself.
func (v *docsTab) show(page app.PreviewOpened, asked bool) {
	same := page.Path == v.page.Path
	v.pages.Show(page.Path)
	v.page = page
	if asked || !same || v.notice.canRetry.Get() {
		v.load()
	}
}

func (v *docsTab) step(steps int) {
	if file, ok := v.pages.Beside(steps); ok {
		v.c.openPage(file)
	}
}

// load loads the current page, also if it is there already.
func (v *docsTab) load() {
	v.stop()
	v.notice.say("", false)
	v.draw()
	if v.page.Path == "" || !v.onScreen {
		return
	}
	if v.page.Markdown {
		v.view.leave()
		v.read()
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
func (v *docsTab) draw() {
	open := v.page.Path != ""
	v.title.Set(shownName(v.page.Path))
	v.hasPage.Set(open)
	v.isEmpty.Set(!open)
	v.hasText.Set(v.page.Markdown && v.page.Path == v.textOf)
	has := func(steps int) bool {
		_, ok := v.pages.Beside(steps)
		return ok
	}
	v.hasBack.Set(has(-1))
	v.hasNext.Set(has(1))
}

// read reads the Markdown file, and reads it again when it changes.
func (v *docsTab) read() {
	name, project := v.page.Path, files.In(v.c.session.Workspace())
	v.reading.run(v.c, func(context.Context) func() {
		before := project.Stamp(name)
		content, err := project.File(name)
		return func() {
			v.present(name, content.Text, err)
			v.watching.run(v.c, func(ctx context.Context) func() {
				for project.Stamp(name) == before {
					select {
					case <-ctx.Done():
						return func() {}
					case <-time.After(docCheck):
					}
				}
				return v.read
			})
		}
	})
}

// present shows the text of a Markdown file. The same file stays where the user scrolled it.
func (v *docsTab) present(name, text string, err error) {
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
	if name != v.textOf {
		v.replaceText(name, text)
	} else if text != v.text.Text() {
		x, y := v.text.Root().ScrollX, v.text.Root().ScrollY
		v.w.report("Show the document", v.text.SetText(text))
		v.w.ui.Post(func() {
			if name == v.textOf {
				v.w.report("Show the document", v.w.ui.ScrollTo(v.textID, x, y))
			}
		})
	}
	v.draw()
}

// replaceText makes another view, because the folder of the pictures can't be changed.
func (v *docsTab) replaceText(name, text string) {
	v.removeText()
	v.made++
	id := fmt.Sprintf("docs-text-%d", v.made)
	folder := filepath.Join(v.c.session.Workspace(), filepath.FromSlash(path.Dir(name)))
	err := v.w.ui.AddChildTree("docs-text", fluidui.NewMarkdownView(fluidui.MarkdownViewOptions{
		Text: text, OnLink: v.follows, Images: fluidui.MarkdownImageOptions{BaseDir: folder},
		Flex: &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)},
	}).ID(id).Into(&v.text))
	if err != nil {
		v.w.report("Show the document", err)
		return
	}
	v.textID, v.textOf = id, name
}

func (v *docsTab) removeText() {
	if v.textID == "" {
		return
	}
	v.w.report("Close the document", v.w.ui.RemoveTree(v.textID))
	forgetRemoved(v.w.ui)
	v.text, v.textID, v.textOf = nil, "", ""
}

// follows opens a link in a Markdown file: another page here, any other file of the project
// in Files, and a web address in the browser of the user.
func (v *docsTab) follows(link string) {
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
	if page, err := v.c.session.OpenPreview(file); err == nil {
		v.w.showPage(page, true)
		return
	}
	if !filepath.IsLocal(filepath.FromSlash(file)) {
		v.notice.say("This link leads out of the project, so muxon does not follow it.", false)
		return
	}
	v.w.openInFiles(file)
}

// failed says why the system does not show the page.
func (v *docsTab) failed(err error) {
	if v.page.Path == "" || v.page.Markdown {
		return
	}
	v.notice.say("This page did not load: "+strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")+".\nThe button above shows it in your own browser.", true)
}

// openOutside opens the page in the browser of the user. An error is not logged, because it
// can hold the address.
func (v *docsTab) openOutside() {
	if err := v.w.openURL(v.page.URL); err != nil {
		v.notice.say("Your browser did not open: "+err.Error(), false)
	}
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
