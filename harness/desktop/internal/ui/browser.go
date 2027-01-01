package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
)

// browserTab shows the web pages that the user opens, mainly the one that they are building.
// What the model shows is in the [docsTab]. Only these two have web views.
//
// Every page is untrusted. It has no connection to muxon, and it ends when it is no longer
// on the screen, because even a hidden page can take the keyboard, and with it a key that
// the user types in the settings.
type browserTab struct {
	w        *Window
	onScreen bool

	// folder is the project of the open session, or "", and visits is what was opened in
	// each.
	folder string
	visits map[string]*state.Visits

	view *webView

	// address is the text in the address field. notice says what went wrong.
	address                             *fluidui.Property[string]
	notice                              notice
	hasAddress, isNew, hasBack, hasNext *fluidui.Property[bool]
}

func newBrowserTab(w *Window) *browserTab {
	flag := func() *fluidui.Property[bool] { return fluidui.NewProperty(false) }
	address := fluidui.NewProperty("")
	address.MarkSecret()
	v := &browserTab{
		w: w, visits: map[string]*state.Visits{}, address: address, notice: newNotice(), isNew: fluidui.NewProperty(true),
		hasAddress: flag(), hasBack: flag(), hasNext: flag(),
	}
	v.view = newWebView(w, "browser-view", v.failed)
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
		v.notice.element("browser", v.load),
		fill(fluidui.FlexColumn(
			fluidui.Text("Look at a web page").Weight(600),
			fluidui.Text("Enter an address, such as the one that your dev server prints. A link to a site that you did not open here does nothing.").
				FontSize(13).Muted().TextAlign(fluidui.TextAlignCenter).MaxWidth(fluidui.Px(320)),
		).Center().Gap(8)).BindVisible(v.isNew),
		fill(fluidui.FlexColumn(v.view.element())).BindVisible(v.hasAddress),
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
	v.view.rest()
}

// close has nothing to do: the web view closes with the window.
func (v *browserTab) close() {}

// follow shows the page that the user opened last in the project of c. The projects have no
// cookies in common, because their servers often have the same address.
func (v *browserTab) follow(c *chatView) {
	folder := ""
	if c != nil {
		folder = c.session.Workspace()
	}
	if folder == v.folder {
		return
	}
	v.view.remove()
	v.folder = folder
	v.load()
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
		v.notice.say(sentence(err.Error())+".", false)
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
	v.write(address.String())
	v.notice.say("", false)
	v.draw()
	if ok && v.onScreen {
		v.view.open(address.String(), v.here().Origins())
	}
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
	if scheme, guessed := address.Scheme(); guessed {
		lines = append(lines, fmt.Sprintf("muxon chose %s, because you did not write http:// or https://.", scheme))
	}
	lines = append(lines, "If it leads to another site, enter that address. Downloads only work in your own browser.")
	v.notice.say(strings.Join(lines, "\n"), true)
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
		v.notice.say(sentence(err.Error())+".", false)
		return
	}
	if err := v.w.openURL(address.String()); err != nil {
		v.notice.say("Your browser did not open: "+err.Error(), false)
	}
}
