package ui

import (
	"cmp"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	pickerWidth  = 720
	pickerInside = pickerWidth - 16
	// pickerProviders is the width of the providers beside the models.
	pickerProviders = 168
	pickerHeight    = 336
)

// modelPicker shows the model in use in the prompt box, and lets the user pick another
// one of any provider that is ready. Its fields belong to the UI thread.
type modelPicker struct {
	c *chatView
	// label is the text of the button, and name what a screen reader says for it.
	label *fluidui.Property[string]
	name  string
	// idle is unset while a provider is being connected.
	idle *fluidui.Property[bool]
	hint *fluidui.Property[string]
	// problem says what could not be read when the list was opened.
	problem string
	open    bool
	// groups are the providers that are ready. only is the one whose models the list shows, or
	// empty for all of them.
	groups    []app.ModelGroup
	only      string
	providers *fluidui.VirtualList
	// options are the models of the list, by the ID of their item.
	options map[string]app.ModelOption
}

func newModelPicker(c *chatView) *modelPicker {
	return &modelPicker{c: c, label: fluidui.NewProperty(""), idle: fluidui.NewProperty(true), hint: fluidui.NewProperty("")}
}

func (p *modelPicker) element() fluidui.Element {
	button := fluidui.Button("").BindText(p.label).ID("model").Variant(fluidui.Ghost).Small().
		MaxWidth(fluidui.Px(440)).Trigger("model-picker").BindEnabled(p.idle)
	button.Widget.Flex.Shrink = 1
	button.Widget.Icons = fluidui.IconSlots{Trailing: lucide.ChevronsUpDown}
	button.Widget.Accessibility = &fluidui.AccessibilityOptions{Label: &p.name}
	setUp := fluidui.Button("Set up providers").Icon("settings").ID("model-providers").Variant(fluidui.Outline).Small().NoShrink().
		OnClick(func() {
			p.close()
			p.c.w.settings.show()
		})
	return fluidui.FlexRow(button,
		fluidui.NewPopover(fluidui.PopoverProps{
			Options:      fluidui.PopoverOptions{AnchorID: "model", Side: fluidui.PopoverTop, Align: fluidui.PopoverStart},
			OnOpenChange: p.toggled,
		}, fluidui.FlexColumn(
			fluidui.FlexRow(fluidui.NewCommand(fluidui.CommandProps{
				Options: fluidui.CommandOptions{
					Placeholder: "Search models", EmptyText: "No model has these words in its name.", Loop: true, Filter: matchModel,
				},
				OnSelect: func(picked fluidui.CommandSelection) { p.pick(picked.ID) },
			}).ID("model-list").Width(fluidui.Px(pickerInside-pickerProviders-8)).Height(fluidui.Px(pickerHeight)),
				fluidui.NewVirtualList(fluidui.VirtualListOptions{
					RowHeight: 32, Count: 1, Paint: p.paintProvider, AccessibleLabel: p.describeProvider,
					OnSelect: p.filter, OnActivate: func(int) { p.search() },
				}).ID("model-providers-list").Into(&p.providers).Width(fluidui.Px(pickerProviders)).Height(fluidui.Px(pickerHeight)),
			).Direction(fluidui.RowReverse).Gap(8),
			fluidui.FlexRow(
				fluidui.Text("").BindText(p.hint).ID("model-hint").FontSize(12).Muted().Grow(1).Basis(fluidui.Px(0)),
				setUp,
			).Width(fluidui.Px(pickerInside)).Gap(12).Align(fluidui.AlignCenter),
		).Gap(8).WithBounds(fluidui.Rect{X: 8, Y: 8, W: pickerInside})).ID("model-picker").WithBounds(fluidui.Rect{W: pickerWidth}),
	).MinWidth(fluidui.Px(0))
}

// matchModel ranks a model for a search the way the CLI does.
func matchModel(name, query string, provider []string) float64 {
	return float64(app.MatchModelName(name, strings.Join(provider, " "), query))
}

// draw shows the model that works now, and the one of the next goal if that is another one.
func (p *modelPicker) draw(use state.ModelInUse) {
	p.label.Set(use.Label())
	p.name = "Model: " + use.Label()
	p.idle.Set(use.Connecting == "")
}

func (p *modelPicker) close() {
	p.c.w.report("Close the models", p.c.w.ui.CloseOverlay("model-picker"))
}

// toggled fills the list when it opens, first with the models that muxon knows. Then it asks
// the providers for theirs, which costs nothing.
func (p *modelPicker) toggled(open bool) {
	p.open = open
	if !open {
		return
	}
	m := p.c.w.models
	conn := m.connection()
	if found, ok := state.FindProvider(m.found, conn.ProviderID); ok && found.Local {
		delete(m.offers, conn.ProviderID)
	}
	p.problem, p.only = "", ""
	p.c.w.report("Show the models", p.c.w.ui.SetCommandQuery("model-list", ""))
	m.readModels()
	p.offer()
	p.highlight(app.ModelOption{ProviderID: conn.ProviderID, Name: conn.Model}.ID())
	m.load(nil, func(_, err error) {
		if err != nil {
			slog.Error("read the providers", "err", err)
			p.problem = "Some providers are missing here: " + err.Error()
		}
		m.askLocal()
		m.askOthers()
		m.offer()
	})
}

// providerTitle is the text of a row of the providers. The first row is all of them.
func (p *modelPicker) providerTitle(row int) string {
	if row < 1 || row > len(p.groups) {
		return "All providers"
	}
	return p.groups[row-1].Title
}

func (p *modelPicker) describeProvider(row int) string {
	if row < 1 || row > len(p.groups) {
		return "Models of all providers"
	}
	if p.groups[row-1].NeedsKey {
		return "Only models of " + p.providerTitle(row) + ", which needs a key"
	}
	return "Only models of " + p.providerTitle(row)
}

func (p *modelPicker) paintProvider(r *fluidui.Renderer, row int, b fluidui.Rect, state fluidui.VirtualRowState) {
	paintListRow(r, b, state)
	icon := fluidui.Rect{X: b.X + 8, Y: b.Y + (b.H-16)/2, W: 16, H: 16}
	if row > 0 && row <= len(p.groups) {
		p.c.w.models.logos[p.groups[row-1].ProviderID].paint(r, icon)
	} else if err := r.DrawIcon(icon, lucide.Layers, fluidui.IconOptions{Color: r.Theme.MutedForeground}); err != nil {
		slog.Debug("draw the icon of all providers", "err", err)
	}
	text := fluidui.Rect{X: b.X + 32, Y: b.Y, W: b.W - 40, H: b.H}
	r.DrawIconLabel(text, p.providerTitle(row), fluidui.IconSlots{}, fluidui.TextProps{Size: 13, Weight: 500}, r.Theme.Foreground)
}

// filter shows only the models of the provider in that row.
func (p *modelPicker) filter(row int) {
	p.only = ""
	if row > 0 && row <= len(p.groups) {
		p.only = p.groups[row-1].ProviderID
	}
	p.offer()
	conn := p.c.w.models.connection()
	p.highlight(app.ModelOption{ProviderID: conn.ProviderID, Name: conn.Model}.ID())
}

// search goes back to the words to search for.
func (p *modelPicker) search() { p.c.w.report("Focus", p.c.w.ui.Focus("model-list::input")) }

// shown are the providers whose models the list has. If the chosen one is not ready any
// longer, it has all of them again.
func (p *modelPicker) shown() []app.ModelGroup {
	at := slices.IndexFunc(p.groups, func(g app.ModelGroup) bool { return g.ProviderID == p.only })
	p.providers.SetCount(len(p.groups) + 1)
	p.providers.Select(at + 1)
	if at < 0 {
		p.only = ""
		return p.groups
	}
	return p.groups[at : at+1]
}

// highlight moves to an option, if the list shows it.
func (p *modelPicker) highlight(id string) {
	if _, ok := p.options[id]; ok {
		p.c.w.report("Show the models", p.c.w.ui.SetCommandSelected("model-list", id))
	}
}

// offer shows the present models. The search and the option that the user is at stay.
// The list is emptied first, which scrolls it to the top, so that the first provider
// keeps its heading.
func (p *modelPicker) offer() {
	ui, m := p.c.w.ui, p.c.w.models
	list, ok := ui.Lookup("model-list")
	if !p.open || !ok {
		return
	}
	var (
		headings []fluidui.CommandGroup
		items    []fluidui.CommandItem
	)
	p.options = map[string]app.ModelOption{}
	p.groups = app.ModelGroups(m.found, m.connection(), m.offers)
	for i, group := range p.shown() {
		heading := group.Title
		if group.NeedsKey {
			heading += " · needs a key"
		}
		headings = append(headings, fluidui.CommandGroup{ID: group.ProviderID, Heading: heading, SeparatorBefore: i > 0})
		item := fluidui.CommandItem{Group: group.ProviderID, Keywords: []string{group.Title, group.ProviderID}}
		item.PaintIcon = m.logos[group.ProviderID].paint
		for _, option := range group.Models {
			item.ID, item.Text, item.Shortcut = option.ID(), option.Text(), option.Price
			item.Icons.Trailing = lucide.Invalid
			if option.InUse {
				item.Icons.Trailing = lucide.Check
			}
			p.options[item.ID] = option
			items = append(items, item)
		}
		if group.Missing != "" {
			item.ID, item.Text, item.Disabled = app.ModelOption{ProviderID: group.ProviderID}.ID(), group.Missing, true
			items = append(items, item)
		}
	}
	at := list.Command.Selected
	list.Command.Groups = headings
	p.c.w.report("Show the models", errors.Join(ui.SetCommandItems("model-list", nil), ui.SetCommandItems("model-list", items)))
	if now, err := ui.CommandState("model-list"); err == nil && slices.Contains(now.VisibleIDs, at) {
		p.highlight(at)
	}
	p.hint.Set(p.advice())
	if m.loaded && len(p.options) == 0 && len(m.asking) == 0 {
		p.c.w.report("Focus", ui.Focus("model-providers"))
	}
}

func (p *modelPicker) advice() string {
	m := p.c.w.models
	switch {
	case p.problem != "":
		return p.problem
	case !m.loaded:
		return "Looking for the providers that are ready…"
	case len(p.options) == 0:
		return "No provider is ready yet. Set one up to choose a model."
	case !slices.ContainsFunc(p.groups, func(g app.ModelGroup) bool { return !g.NeedsKey && len(g.Models) > 0 }):
		return "No provider is ready yet. Choose a model to set up its provider."
	case p.only != "" && m.unanswered[p.only] != nil && p.only != m.connection().ProviderID:
		return p.providerTitle(p.providers.Selected()) + " did not list its models, so these are the ones that muxon knows."
	case p.only != "" && p.locked(p.only):
		return "Choose a model to set up " + p.providerTitle(p.providers.Selected()) + "."
	case m.modelNote.Get() != "" && (p.only == "" || p.only == m.connection().ProviderID):
		return m.modelNote.Get()
	case m.refreshing:
		return "Asking the providers for their models…"
	case len(p.groups) > 1:
		return "muxon checks a model of another provider with one small request."
	default:
		return ""
	}
}

// locked reports whether the provider with that id needs a key.
func (p *modelPicker) locked(id string) bool {
	return slices.ContainsFunc(p.groups, func(g app.ModelGroup) bool { return g.ProviderID == id && g.NeedsKey })
}

// pick uses a model of the list and goes back to the prompt.
func (p *modelPicker) pick(id string) {
	option, ok := p.options[id]
	if !ok {
		return
	}
	p.close()
	m := p.c.w.models
	if option.NeedsKey {
		m.wanted = option
		p.c.w.settings.show()
		p.c.w.settings.turnTo(page{provider: option.ProviderID})
		return
	}
	p.c.focus()
	conn := m.connection()
	switch {
	case conn.Provider == nil || conn.ProviderID != option.ProviderID:
		p.connect(option)
	case conn.Model != option.Name:
		text, err := m.use(option.Name)
		if err != nil {
			text = "The model is not changed: " + err.Error()
		}
		p.c.note(text, err != nil)
	}
}

// connect uses a model of a provider that is not in use yet.
func (p *modelPicker) connect(option app.ModelOption) {
	c, m := p.c, p.c.w.models
	fail := func(err error) {
		text := sentence(err.Error())
		if c.view() != nil {
			text += p.kept()
		}
		c.note(text, true)
	}
	provider, ok := state.FindProvider(m.found, option.ProviderID)
	if !ok {
		fail(fmt.Errorf("the provider %s is gone", option.ProviderID))
		return
	}
	work, said, err := m.connecting(provider, "", option.Name)
	if err != nil {
		fail(err)
		return
	}
	m.load(work, func(err, loadErr error) {
		if loadErr != nil {
			slog.Error("read the providers", "err", loadErr)
		}
		switch {
		case err != nil && c.over:
			c.w.report("Choose a model", err)
		case err != nil:
			slog.Error("connect", "provider", option.ProviderID, "err", err)
			fail(err)
		case c.view() != nil:
			c.note(said(), false)
		}
	})
}

// kept says which model stays in use after a failure.
func (p *modelPicker) kept() string {
	if use := p.c.w.models.inUse(); use.Name != "" {
		return "\nThis chat stays with " + cmp.Or(use.Next, use.Name) + "."
	}
	return ""
}
