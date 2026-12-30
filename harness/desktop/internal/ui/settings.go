package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/security"
)

// The pages of the settings that are not a provider.
const (
	noPage     = ""
	addPage    = "add a provider"
	serverPage = "connect a server"
	rolesPage  = "models for all providers"
)

// page is what the settings show beside the list: a provider, or one of the pages
// above.
type page struct{ provider, name string }

// settingsView shows every provider and changes what the user set for it. Its fields
// belong to the UI thread.
type settingsView struct {
	w      *Window
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup

	open, closed *fluidui.Property[bool]
	// ready is unset while work runs, and loaded is set once found is filled.
	ready  *fluidui.Property[bool]
	loaded bool
	found  app.Settings
	at     page
	// typed holds what the user filled in on each page and did not save.
	typed map[page]map[string]*fluidui.Property[string]

	list    *fluidui.VirtualList
	said    *fluidui.Property[string]
	hasSaid *fluidui.Property[bool]

	// conn is the connection made here while no chat is open.
	conn app.Connection
	// names are the models that the provider listedBy says it has.
	names     []string
	listedBy  string
	listing   bool
	modelNote *fluidui.Property[string]
}

func newSettingsView(w *Window) *settingsView {
	v := &settingsView{
		w:    w,
		open: fluidui.NewProperty(false), closed: fluidui.NewProperty(true), ready: fluidui.NewProperty(true),
		said: fluidui.NewProperty(""), hasSaid: fluidui.NewProperty(false), modelNote: fluidui.NewProperty(""),
		typed: map[page]map[string]*fluidui.Property[string]{},
	}
	v.ctx, v.cancel = context.WithCancel(context.Background())
	return v
}

func (v *settingsView) element() fluidui.Element {
	other := func(id, label, icon, name string) fluidui.Element {
		button := fluidui.Button(label).Icon(icon).ID(id).Variant(fluidui.Ghost).Small().OnClick(func() { v.turnTo(page{name: name}) })
		button.Widget.LabelStart = true
		return button
	}
	fill := &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)}
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			fluidui.Text("Providers").FontSize(16).Weight(700).Grow(1),
			fluidui.Button("Close").Icon("x").ID("settings-close").AccessibleName("Close the settings").Variant(fluidui.Ghost).Small().OnClick(v.leave),
		).Align(fluidui.AlignCenter).NoShrink(),
		fluidui.FlexRow(
			fluidui.FlexColumn(
				fluidui.NewVirtualList(fluidui.VirtualListOptions{
					Flex: fill, RowHeight: 44, Paint: v.paintProvider, AccessibleLabel: v.describeProvider, OnSelect: v.selectProvider,
				}).ID("settings-providers").Into(&v.list),
				other("settings-add", "Add a provider", "plus", addPage),
				other("settings-server", "Connect a muxon-server", "server", serverPage),
				other("settings-roles", "Models for all providers", "cpu", rolesPage),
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
	v.open.Set(true)
	v.closed.Set(false)
	v.say("", state.Plain)
	v.run("", nil, nil)
}

// hide shows the chat again. It forgets what the user typed, which may be a key.
func (v *settingsView) hide() {
	v.open.Set(false)
	v.closed.Set(true)
	clear(v.typed)
}

func (v *settingsView) leave() {
	v.hide()
	v.w.ui.Post(func() {
		if v.w.chat != nil {
			v.w.report("Focus", v.w.chat.prompt.Focus())
		}
	})
}

func (v *settingsView) close() {
	v.cancel()
	v.work.Wait()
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
	v.work.Go(func() {
		var err error
		if work != nil {
			err = work(v.ctx)
		}
		found, loadErr := app.LoadSettings()
		v.w.ui.Post(func() {
			v.found, v.loaded = found, true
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

// connection is what the open chat uses, or what was connected here without one.
func (v *settingsView) connection() app.Connection {
	if v.w.chat != nil {
		return v.w.chat.session.Connection()
	}
	return v.conn
}

func (v *settingsView) setConnection(conn app.Connection) {
	if v.w.chat == nil {
		v.conn = conn
		return
	}
	v.w.chat.session.SetConnection(conn)
	v.w.chat.status.draw()
}

// connected reports whether p is the provider in use.
func (v *settingsView) connected(p app.ProviderInfo) bool {
	conn := v.connection()
	return conn.Provider != nil && conn.ProviderID == p.ID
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
		v.w.report("Focus", v.w.ui.Focus("settings-providers"))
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

// mark selects the row of the provider that is shown, or no row.
func (v *settingsView) mark() {
	selected := -1
	for i, p := range v.found.Providers {
		if p.ID == v.at.provider {
			selected = i
		}
	}
	v.list.Select(selected)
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
	v.listModels()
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
func (v *settingsView) forget(at page) { delete(v.typed, at) }

func (v *settingsView) providerStatus(p app.ProviderInfo) (string, state.Tone) {
	key, tone := state.KeyShort(p)
	switch {
	case v.connected(p):
		return "In use", state.Good
	case p.ID == v.found.Next:
		return key + " · new chats use it", tone
	default:
		return key, tone
	}
}

func (v *settingsView) describeProvider(index int) string {
	p := v.found.Providers[index]
	status, _ := v.providerStatus(p)
	return p.Title + ", " + status
}

func (v *settingsView) paintProvider(r *fluidui.Renderer, index int, b fluidui.Rect, row fluidui.VirtualRowState) {
	p := v.found.Providers[index]
	paintListRow(r, b, row)
	status, _ := v.providerStatus(p)
	r.Text(fluidui.Rect{X: b.X + 10, Y: b.Y + 4, W: b.W - 20, H: 18}, p.Title, 13, 500, r.Theme.Foreground, false)
	r.Text(fluidui.Rect{X: b.X + 10, Y: b.Y + 23, W: b.W - 20, H: 16}, status, 11, 400, r.Theme.MutedForeground, false)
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
