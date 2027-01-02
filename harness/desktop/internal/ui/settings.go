package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

// The pages of the settings that are not a provider.
const (
	noPage      = ""
	generalPage = "general"
	secretsPage = "secrets"
	addPage     = "add a provider"
	serverPage  = "connect a server"
	rolesPage   = "models for all providers"
)

// pageButtons are the IDs of the buttons that open these pages.
var pageButtons = map[string]string{
	generalPage: "settings-general", secretsPage: "settings-secrets", addPage: "settings-add", serverPage: "settings-server", rolesPage: "settings-roles",
}

// page is what the settings show beside the list: a provider, or one of the pages
// above, of which secretsPage can show a single secret.
type page struct{ provider, name, secret string }

// settingsView shows the general settings and every provider, and changes what the user set.
// Its fields belong to the UI thread.
type settingsView struct {
	*models

	open *fluidui.Property[bool]
	// ready is unset while work runs.
	ready *fluidui.Property[bool]
	at    page
	// typed holds what the user filled in on each page and did not save.
	typed map[page]map[string]*fluidui.Property[string]
	// switches are the same for the switch of a page.
	switches map[page]*fluidui.Property[bool]

	signIn *signIn
	adding *addingModels
	// worktree is whether new sessions start in a worktree.
	worktree *fluidui.Property[bool]

	list    *fluidui.VirtualList
	said    *fluidui.Property[string]
	hasSaid *fluidui.Property[bool]
}

func newSettingsView(m *models) *settingsView {
	return &settingsView{
		models: m, signIn: newSignIn(), adding: newAddingModels(), worktree: fluidui.NewProperty(false),
		open: fluidui.NewProperty(false), ready: fluidui.NewProperty(true),
		said: fluidui.NewProperty(""), hasSaid: fluidui.NewProperty(false),
		typed: map[page]map[string]*fluidui.Property[string]{}, switches: map[page]*fluidui.Property[bool]{},
	}
}

func (v *settingsView) element() fluidui.Element {
	other := func(name, label, icon string) fluidui.Element {
		button := fluidui.Button(label).Icon(icon).ID(pageButtons[name]).Variant(fluidui.Ghost).Small().OnClick(func() { v.turnTo(page{name: name}) })
		button.Widget.LabelStart = true
		return button
	}
	fill := &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)}
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			fluidui.Text("Settings").FontSize(16).Weight(700).Grow(1),
			fluidui.Button("Close").Icon("x").ID("settings-close").AccessibleName("Close the settings").Variant(fluidui.Ghost).Small().OnClick(v.leave),
		).Align(fluidui.AlignCenter).NoShrink(),
		fluidui.FlexRow(
			fluidui.FlexColumn(
				other(generalPage, "General", "settings"),
				other(secretsPage, "Secrets", "key-round"),
				fluidui.Text("Providers").FontSize(12).Weight(600).Muted().NoShrink().Padding(12, 0, 4, 10),
				fluidui.NewVirtualList(fluidui.VirtualListOptions{
					Flex: fill, RowHeight: 44, Paint: v.paintProvider, AccessibleLabel: v.describeProvider, OnSelect: v.selectProvider,
				}).ID("settings-providers").Into(&v.list),
				other(addPage, "Add a provider", "plus"),
				other(serverPage, "Connect a muxon-server", "server"),
				other(rolesPage, "Models for all providers", "cpu"),
			).Width(fluidui.Px(240)).NoShrink().Gap(4),
			fluidui.FlexColumn(
				fluidui.Text("").BindText(v.said).ID("settings-said").FontSize(13).MaxWidth(fluidui.Px(pageWidth)).NoShrink().BindVisible(v.hasSaid),
				v.scrollArea(fluidui.FlexColumn().ID("settings-page")),
			).ID("settings-side").Grow(1).Basis(fluidui.Px(0)).Gap(8),
		).Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).Gap(20).Align(fluidui.AlignStretch),
	).ID("settings").Grow(1).Basis(fluidui.Px(0)).Gap(12).Padding(12, 16, 16, 16)
}

func (v *settingsView) scrollArea(content fluidui.Element) fluidui.Element {
	return fluidui.NewScrollArea(fluidui.ScrollAreaProps{}, content).ID("settings-scroll").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0))
}

// show opens the settings over the chat.
func (v *settingsView) show() {
	v.w.documents.hide()
	v.open.Set(true)
	v.w.cover()
	v.say("", state.Plain)
	v.run("", nil, nil)
}

// hide shows the chat again. It forgets what the user typed, which may be a key, and does
// not wait for a sign-in any longer.
func (v *settingsView) hide() {
	v.signIn.stop()
	v.open.Set(false)
	v.w.cover()
	clear(v.typed)
	clear(v.switches)
	v.wanted = app.ModelOption{}
}

func (v *settingsView) leave() {
	v.hide()
	v.w.ui.Post(func() {
		if v.w.chat != nil {
			v.w.showPrompt()
		}
	})
}

// run does work away from the UI thread, reads the settings again and shows them.
// One piece of work runs at a time. After success it says what done returns.
func (v *settingsView) run(doing string, work func(context.Context) error, done func() string) {
	if !v.ready.Get() {
		return
	}
	v.ready.Set(false)
	if doing != "" {
		v.say(doing, state.Plain)
	}
	v.load(work, func(err, loadErr error) {
		v.ready.Set(true)
		switch {
		case err != nil:
			v.fail(err)
		case done != nil:
			v.say(done(), state.Good)
		}
		if loadErr != nil {
			v.fail(errors.Join(err, fmt.Errorf("some settings are missing here: %w", loadErr)))
		}
		v.refresh()
	})
}

// fail tells the user about err, in a toast if the settings are closed by then.
func (v *settingsView) fail(err error) {
	err = errors.New(security.RedactSecrets(err.Error()))
	if !v.open.Get() {
		v.w.report("Settings", err)
		return
	}
	slog.Error("settings", "err", err)
	v.say(sentence(err.Error()), state.Bad)
	v.w.ui.AnnounceAccessibility(err.Error(), true)
}

func (v *settingsView) say(text string, tone state.Tone) {
	v.said.Set(breakLong(text, pageColumns))
	v.hasSaid.Set(text != "")
	if widget, ok := v.w.ui.Lookup("settings-said"); ok {
		widget.Tone = tones[tone]
	}
}

// follow shows a connection that was not made here. The field that the user types in
// keeps the focus.
func (v *settingsView) follow() {
	if !v.open.Get() || !v.loaded || !v.ready.Get() {
		return
	}
	focused := v.w.ui.Focused()
	v.draw(false)
	if _, ok := v.w.ui.Lookup(focused); ok {
		v.w.report("Focus", v.w.ui.Focus(focused))
	}
}

// refresh shows the list and the page again after the settings changed.
func (v *settingsView) refresh() {
	v.list.SetCount(len(v.found.Providers))
	if _, ok := state.FindProvider(v.found, v.at.provider); !ok && v.at.name == noPage {
		v.at = page{}
		if len(v.found.Providers) > 0 {
			v.at.provider = v.firstShown()
		}
	}
	v.mark()
	v.draw(false)
	if v.w.asking == 0 && v.open.Get() {
		focus := "settings-providers"
		switch v.at.name {
		case generalPage:
			focus = "settings-worktree"
		case secretsPage:
			focus = pageButtons[secretsPage]
		}
		v.w.report("Focus", v.w.ui.Focus(focus))
	}
}

// firstShown is the provider in use, the one of new chats, the one that muxon would
// use if it had a key, or the first of the list.
func (v *settingsView) firstShown() string {
	conn := v.connection()
	ids := []string{v.found.Next, conn.ProviderID}
	if conn.Provider != nil {
		ids = []string{conn.ProviderID}
	}
	for _, id := range ids {
		if _, ok := state.FindProvider(v.found, id); ok {
			return id
		}
	}
	return v.found.Providers[0].ID
}

// mark selects the row of the provider or the button of the page that is shown.
func (v *settingsView) mark() {
	selected := -1
	for i, p := range v.found.Providers {
		if p.ID == v.at.provider {
			selected = i
		}
	}
	v.list.Select(selected)
	for name, id := range pageButtons {
		if button, ok := v.w.ui.Lookup(id); ok {
			button.Variant = fluidui.Ghost
			if name == v.at.name {
				button.Variant = fluidui.Secondary
			}
		}
	}
}

func (v *settingsView) selectProvider(index int) {
	if index >= 0 && index < len(v.found.Providers) {
		v.turnTo(page{provider: v.found.Providers[index].ID})
	}
}

// turnTo shows a page. It waits for the next frame, because it removes the widgets
// that the user may have pressed.
func (v *settingsView) turnTo(to page) {
	v.w.ui.Post(func() {
		if !v.loaded || v.at == to {
			return
		}
		v.at = to
		if v.ready.Get() {
			v.say("", state.Plain)
		}
		v.mark()
		v.draw(true)
	})
}

// draw makes the page again. A page that is new starts at its top.
func (v *settingsView) draw(top bool) {
	if top {
		v.w.report("Show the settings", v.w.ui.RemoveTree("settings-scroll"))
		v.w.report("Show the settings", v.w.ui.AddChildTree("settings-side", v.scrollArea(v.page())))
	} else {
		v.w.report("Show the settings", v.w.ui.RemoveTree("settings-page"))
		v.w.report("Show the settings", v.w.ui.AddChildTree("settings-scroll", v.page()))
	}
	forgetRemoved(v.w.ui)
	if p, ok := state.FindProvider(v.found, v.at.provider); ok && v.connected(p) {
		v.readModels()
	}
}

// input is what the user typed for a field of the page, which starts as value.
func (v *settingsView) input(id, value string) *fluidui.Property[string] {
	if v.typed[v.at] == nil {
		v.typed[v.at] = map[string]*fluidui.Property[string]{}
	}
	inputs := v.typed[v.at]
	if inputs[id] == nil {
		inputs[id] = fluidui.NewProperty(value)
	}
	return inputs[id]
}

// forget drops what the user typed on a page, once it is saved or not wanted.
func (v *settingsView) forget(at page) {
	delete(v.typed, at)
	delete(v.switches, at)
}

func (v *settingsView) providerStatus(p app.ProviderInfo) string {
	key, _ := state.KeyShort(p)
	switch {
	case v.connected(p):
		return "In use"
	case p.ID == v.found.Next:
		return key + " · new chats use it"
	default:
		return key
	}
}

func (v *settingsView) describeProvider(index int) string {
	p := v.found.Providers[index]
	status := v.providerStatus(p)
	return p.Title + ", " + status
}

func (v *settingsView) paintProvider(r *fluidui.Renderer, index int, b fluidui.Rect, row fluidui.VirtualRowState) {
	p := v.found.Providers[index]
	paintListRow(r, b, row)
	status := v.providerStatus(p)
	v.logos[p.ID].paint(r, fluidui.Rect{X: b.X + 10, Y: b.Y + (b.H-20)/2, W: 20, H: 20})
	r.Text(fluidui.Rect{X: b.X + 40, Y: b.Y + 4, W: b.W - 50, H: 18}, p.Title, 13, 500, r.Theme.Foreground, false)
	r.Text(fluidui.Rect{X: b.X + 40, Y: b.Y + 23, W: b.W - 50, H: 16}, status, 11, 400, r.Theme.MutedForeground, false)
}

// paintListRow fills the row that is selected or under the pointer.
func paintListRow(r *fluidui.Renderer, b fluidui.Rect, row fluidui.VirtualRowState) {
	switch {
	case row.Selected:
		r.Fill(b, 6, r.Theme.Accent)
	case row.Hovered:
		r.Fill(b, 6, r.Theme.Muted)
	}
}
