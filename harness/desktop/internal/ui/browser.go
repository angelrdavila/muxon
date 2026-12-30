package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

// browserTab shows web pages: mainly the one that the user is building, and those that the
// model shows. It has the only parts of the app that are web views.
//
// Every page is untrusted. It has no connection to muxon, and it ends when it is no longer
// on the screen, because even a hidden page can take the keyboard, and with it a key that
// the user types in the settings.
type browserTab struct {
	w        *Window
	onScreen bool

	// c is the open session, or nil. folder is its project, or "", and visits is what was
	// opened in each.
	c      *chatView
	folder string
	visits map[string]*state.Visits

	// own has the pages that the user opened, and served those of the server of c. They are
	// apart so that neither may lead to the other, and so that the user is still logged in
	// to their own page after the model showed one. At most one of them is on the screen.
	own, served *webView

	// address is the text in the address field. written is what muxon put there last, and
	// notice says what went wrong.
	address, notice                                          *fluidui.Property[string]
	written                                                  string
	hasNotice, canRetry, hasAddress, isNew, hasBack, hasNext *fluidui.Property[bool]
}

func newBrowserTab(w *Window) *browserTab {
	flag := func() *fluidui.Property[bool] { return fluidui.NewProperty(false) }
	address := fluidui.NewProperty("")
	address.MarkSecret()
	v := &browserTab{
		w: w, visits: map[string]*state.Visits{}, address: address, notice: fluidui.NewProperty(""), isNew: fluidui.NewProperty(true),
		hasNotice: flag(), canRetry: flag(), hasAddress: flag(), hasBack: flag(), hasNext: flag(),
	}
	v.own, v.served = newWebView(w, "browser-own", v.failed), newWebView(w, "browser-served", v.failed)
	return v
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
		fill(fluidui.FlexColumn(v.own.element(), v.served.element())).BindVisible(v.hasAddress),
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
	v.own.rest()
	v.served.rest()
}

// close has nothing to do: the web views close with the window.
func (v *browserTab) close() {}

// follow shows the page that c showed last, or else the one that the user opened in its
// project. The addresses of other sessions no longer lead anywhere. The projects have no
// cookies in common, because their servers often have the same address.
func (v *browserTab) follow(c *chatView) {
	if c == v.c {
		return
	}
	v.c = c
	folder := ""
	if c != nil {
		folder = c.session.Workspace()
	}
	before, _ := v.here().Current()
	moved := folder != v.folder
	if moved {
		v.own.remove()
	}
	v.served.remove()
	v.folder = folder
	v.here().EndServer()
	if c != nil {
		if page, ok := c.session.LastPreview(); ok {
			v.add(page)
		}
	}
	if now, _ := v.here().Current(); moved || now != before {
		v.load()
		return
	}
	v.draw()
}

// here is what was opened in the present project.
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

// add makes a page of the session the current address.
func (v *browserTab) add(page app.PreviewOpened) {
	address, err := state.ParseAddress(page.URL)
	if err != nil {
		v.w.report("Show the page", err)
		return
	}
	v.here().Show(address)
}

// show goes to a page of the session. If the user did not ask for it, a page that is there
// already stays as it is, because it loads again by itself, and so does what the user is
// typing in the address field.
func (v *browserTab) show(page app.PreviewOpened, asked bool) {
	before, _ := v.here().Current()
	v.add(page)
	now, _ := v.here().Current()
	switch {
	case !asked && now == before && !v.canRetry.Get():
	case !asked && v.w.ui.Focused() == "browser-address" && v.address.Get() != v.written:
		v.open()
	default:
		v.load()
	}
}

// load loads the address where the user is, also if it is there already.
func (v *browserTab) load() {
	address, _ := v.here().Current()
	v.write(address.String())
	v.open()
}

// open is load without a change in the address field.
func (v *browserTab) open() {
	v.say("", false)
	v.draw()
	address, ok := v.here().Current()
	if !ok || !v.onScreen {
		return
	}
	view, other := v.own, v.served
	if v.here().Served(address) {
		view, other = other, view
	}
	other.leave()
	view.open(address.String(), v.here().Origins())
}

// draw shows where the user can go from here.
func (v *browserTab) draw() {
	_, ok := v.here().Current()
	v.hasAddress.Set(ok)
	v.isNew.Set(!ok)
	v.hasBack.Set(v.here().Has(-1))
	v.hasNext.Set(v.here().Has(1))
}

// failed says why the system does not show the page. It gives the same kind of error for
// a page that does not load and for a web view that it can't make.
func (v *browserTab) failed(err error) {
	address, ok := v.here().Current()
	if !ok {
		return
	}
	lines := []string{"This page did not load: " + strings.TrimSuffix(strings.TrimSpace(err.Error()), ".") + "."}
	if v.here().Served(address) {
		v.say(lines[0]+"\nThe button beside the address shows it in your own browser.", true)
		return
	}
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
	v.written = text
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

// showPage turns the panel to a page of the open session. asked says that the user wants to
// see it now.
func (w *Window) showPage(page app.PreviewOpened, asked bool) {
	for _, tab := range w.panel.tabs {
		if v, ok := tab.(*browserTab); ok {
			v.show(page, asked)
			w.panel.bring(v, asked)
		}
	}
}
