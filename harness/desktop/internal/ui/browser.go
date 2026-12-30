package ui

import (
	"fmt"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
)

const (
	// blankPage takes the place of a page that has to stop.
	blankPage = `<!doctype html><meta name="color-scheme" content="light dark">`
	// pageGap is how long blankPage stays before the next page. The window hands the content
	// of a view to the system once per frame, so without a gap the system can miss blankPage.
	pageGap = 100 * time.Millisecond
)

// browserTab shows web pages, mainly the one that the user is building. It is the only
// part of the app that is a web view: the system draws it above the window.
//
// The page is untrusted. It has no connection to muxon, and it ends when it is no longer
// on the screen, because even a hidden page can take the keyboard, and with it a key that
// the user types in the settings.
type browserTab struct {
	w        *Window
	onScreen bool

	// folder is the open project, or "", and visits is what the user opened in each.
	folder string
	visits map[string]*state.Visits

	// page is the ID of the web view, or "" if there is none. It has the cookies, and
	// its pages may lead to origins. pages counts the views.
	page    string
	origins []string
	pages   int
	// loads counts what the view was told to show. resting is set while that is blankPage.
	loads   int
	resting bool

	// address is the text in the address field, and notice says what went wrong.
	address, notice                                          *fluidui.Property[string]
	hasNotice, canRetry, hasAddress, isNew, hasBack, hasNext *fluidui.Property[bool]
}

func newBrowserTab(w *Window) *browserTab {
	flag := func() *fluidui.Property[bool] { return fluidui.NewProperty(false) }
	address := fluidui.NewProperty("")
	address.MarkSecret()
	return &browserTab{
		w: w, visits: map[string]*state.Visits{}, address: address, notice: fluidui.NewProperty(""), isNew: fluidui.NewProperty(true),
		hasNotice: flag(), canRetry: flag(), hasAddress: flag(), hasBack: flag(), hasNext: flag(),
	}
}

func (v *browserTab) label() (string, lucide.Icon) { return "Browser", lucide.Globe }

func (v *browserTab) element() fluidui.Element {
	v.listen()
	icon := func(id, name, icon string, do func()) fluidui.Element {
		return fluidui.Button("").Icon(icon).ID(id).AccessibleName(name).WithTooltip(name).Variant(fluidui.Ghost).Small().NoShrink().OnClick(do)
	}
	fill := func(e fluidui.Element) fluidui.Element {
		return e.Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0))
	}
	return fill(fluidui.FlexColumn(
		fluidui.FlexRow(
			icon("browser-back", "Previous address", "arrow-left", func() { v.step(-1) }).BindEnabled(v.hasBack),
			icon("browser-next", "Next address", "arrow-right", func() { v.step(1) }).BindEnabled(v.hasNext),
			icon("browser-load", "Load the address again", "rotate-cw", v.load).BindEnabled(v.hasAddress),
			fluidui.Input().ID("browser-address").Placeholder("localhost:3000").AccessibleName("Address of a web page").
				Grow(1).Basis(fluidui.Px(0)).BindValue(v.address).OnCommit(v.enter),
			icon("browser-outside", "Open in your browser", "external-link", v.openOutside),
		).Gap(4).Align(fluidui.AlignCenter).NoShrink(),
		fluidui.FlexColumn(
			fluidui.Text("").BindText(v.notice).ID("browser-notice").FontSize(13).Fluid(),
			fluidui.FlexRow(
				fluidui.Button("Try again").ID("browser-retry").Variant(fluidui.Outline).Small().OnClick(v.load).BindVisible(v.canRetry),
				fluidui.Button("Hide").ID("browser-hide-notice").AccessibleName("Hide this message").Variant(fluidui.Ghost).Small().OnClick(func() { v.say("", false) }),
			).Gap(8),
		).Fluid().NoShrink().Gap(6).BindVisible(v.hasNotice),
		fill(fluidui.FlexColumn(
			fluidui.Text("Look at a web page").Weight(600),
			fluidui.Text("Enter an address, such as the one that your dev server prints. A link to a site that you did not open here does nothing.").
				FontSize(13).Muted().TextAlign(fluidui.TextAlignCenter).MaxWidth(fluidui.Px(320)),
		).Center().Gap(8)).BindVisible(v.isNew),
		fill(fluidui.FlexColumn().ID("browser-page")).BindVisible(v.hasAddress),
	).ID("browser")).Gap(8)
}

// panelKeys are the names that Wails has for the shortcut of the panel.
var panelKeys = map[string]fluidui.Modifiers{"Cmd+J": {Meta: true}, "Ctrl+J": {Control: true}}

// listen makes the shortcut of the panel work while a page has the keyboard, as far as
// the system tells the window about keys that a web view gets. macOS does.
func (v *browserTab) listen() {
	desktop := application.Get()
	if desktop == nil {
		return
	}
	for name, mods := range panelKeys {
		desktop.KeyBinding.Add(name, func(application.Window) { v.w.ui.Post(func() { v.w.key(fluidui.KeyJ, mods) }) })
	}
}

func (v *browserTab) shown() {
	v.onScreen = true
	v.load()
}

func (v *browserTab) hidden() {
	v.onScreen = false
	v.rest()
}

// close has nothing to do: the web view closes with the window.
func (v *browserTab) close() {}

// follow shows the page of the project of c. The projects have no cookies in common,
// because their servers often have the same address.
func (v *browserTab) follow(c *chatView) {
	folder := ""
	if c != nil {
		folder = c.session.Workspace()
	}
	if folder == v.folder {
		return
	}
	v.folder = folder
	v.removePage()
	v.load()
}

// here is what the user opened in the present project.
func (v *browserTab) here() *state.Visits {
	if v.visits[v.folder] == nil {
		v.visits[v.folder] = &state.Visits{}
	}
	return v.visits[v.folder]
}

func (v *browserTab) enter(typed string) {
	address, err := state.ParseAddress(typed)
	if err != nil {
		v.say(sentence(err.Error())+".", false)
		return
	}
	v.here().Enter(address)
	v.load()
}

func (v *browserTab) step(steps int) {
	v.here().Go(steps)
	v.load()
}

// load loads the address where the user is, also if it is there already.
func (v *browserTab) load() {
	address, ok := v.here().Current()
	v.say("", false)
	v.hasAddress.Set(ok)
	v.isNew.Set(!ok)
	v.hasBack.Set(v.here().Has(-1))
	v.hasNext.Set(v.here().Has(1))
	v.write(address.String())
	if !ok || !v.onScreen {
		return
	}
	isNew := func(origin string) bool { return !slices.Contains(v.origins, origin) }
	if v.page == "" || slices.ContainsFunc(v.here().Origins(), isNew) {
		v.newPage(address)
		return
	}
	v.rest()
	load := v.loads
	time.AfterFunc(pageGap, func() {
		v.w.ui.Post(func() {
			if load == v.loads {
				v.resting = false
				v.fill(address.String(), "")
			}
		})
	})
}

// rest ends the page, and leaves the web view with its cookies for the next one. What
// the page still reports does not count.
func (v *browserTab) rest() {
	v.loads++
	v.resting = true
	v.fill("", blankPage)
}

func (v *browserTab) fill(address, html string) {
	if v.page != "" {
		v.w.report("Show the page", v.w.ui.SetSystemWebViewContent(v.page, address, html))
	}
}

// newPage replaces the web view, because the sites that it may lead to can't be changed.
func (v *browserTab) newPage(address state.Address) {
	v.removePage()
	v.pages++
	v.loads++
	v.resting = false
	v.origins = v.here().Origins()
	page := fmt.Sprintf("browser-page-%d", v.pages)
	err := v.w.ui.AddChildTree("browser-page", fluidui.NewSystemWebView(fluidui.SystemWebViewProps{
		URL: address.String(), JavaScript: true, AllowedOrigins: v.origins,
		OnError: func(err error) { v.w.ui.Post(func() { v.failed(page, err) }) },
	}).ID(page).AccessibleName("Web page").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)))
	if err != nil {
		v.w.report("Show the page", err)
		return
	}
	v.page = page
}

func (v *browserTab) removePage() {
	if v.page == "" {
		return
	}
	v.w.report("Close the page", v.w.ui.RemoveTree(v.page))
	forgetRemoved(v.w.ui)
	v.page = ""
}

// failed says why the system does not show the page. It gives the same kind of error for
// a page that does not load and for a web view that it can't make.
func (v *browserTab) failed(page string, err error) {
	address, ok := v.here().Current()
	if page != v.page || v.resting || !ok {
		return
	}
	lines := []string{"This page did not load: " + strings.TrimSuffix(strings.TrimSpace(err.Error()), ".") + "."}
	if scheme, guessed := address.Scheme(); guessed {
		lines = append(lines, fmt.Sprintf("muxon chose %s, because you did not write http:// or https://.", scheme))
	}
	lines = append(lines, "If it leads to another site, enter that address. Downloads only work in your own browser.")
	v.say(strings.Join(lines, "\n"), true)
}

func (v *browserTab) say(text string, canRetry bool) {
	v.notice.Set(text)
	v.hasNotice.Set(text != "")
	v.canRetry.Set(canRetry)
}

// write puts text in the address field. FluidUI keeps a new value back while the user is in
// the field, so it also replaces what is there.
func (v *browserTab) write(text string) {
	v.address.Set(text)
	if v.w.ui.Focused() == "browser-address" {
		v.w.report("Show the address", v.w.ui.ReplaceText("browser-address", 0, math.MaxInt, text))
	}
}

// openOutside opens the address in the field in the browser of the user. An error is not
// logged, because it can hold the address.
func (v *browserTab) openOutside() {
	address, err := state.ParseAddress(v.address.Get())
	if err != nil {
		v.say(sentence(err.Error())+".", false)
		return
	}
	if err := v.w.openURL(address.String()); err != nil {
		v.say("Your browser did not open: "+err.Error(), false)
	}
}
