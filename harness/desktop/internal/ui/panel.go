package ui

import (
	"log/slog"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/recent"
)

// Widths in logical pixels.
const (
	// minChat is the narrowest chat that is comfortable to use.
	minChat = 400
	// minPanel has room for the row of tabs with the name of one, and minNames with the names
	// of all. FluidUI does not wrap such a row.
	minPanel  = 400
	minNames  = 590
	panelWish = 480
	// divider is the line between the chat and the panel.
	divider = 1
)

// panelTab is a tab of the panel beside the chat. It is made once, with the window, and
// stays when the user opens another session or project. All calls come on the UI thread.
type panelTab interface {
	// label returns the name of the tab, which no other tab has, and its Lucide icon.
	label() (name string, icon lucide.Icon)
	// element returns what the tab shows. It fills the panel, and is made once.
	element() fluidui.Element
	// shown says that the tab is on the screen now.
	shown()
	// hidden says that it no longer is: the user went to another tab, or something covers it,
	// or closed the panel, or the window became too narrow for it. A tab starts hidden.
	hidden()
	// follow says which session is open. It is nil when none is, as at the start. The
	// call is repeated when the user trusts the folder of the session.
	follow(*chatView)
	// close ends the work of the tab, because the window closes.
	close()
}

// typingTab is a panelTab that can have the keyboard for longer, such as a terminal.
type typingTab interface {
	// typing reports whether what the user types goes to the tab.
	typing() bool
}

// panelTabs makes the tabs in the order in which the panel shows them. A new tab needs
// one line here.
func panelTabs(w *Window) []panelTab {
	return []panelTab{
		newChangesTab(w),
		newFilesTab(w),
		newDocsTab(w),
		newTerminalTab(w),
		newBrowserTab(w),
		newWorktreesTab(w),
	}
}

// panel is the part of the window beside the chat. In a narrow window it gives way to the
// chat, and takes the chat's place while the user wants to see it. Its fields belong to
// the UI thread.
type panel struct {
	w    *Window
	tabs []panelTab
	at   panelTab
	// open and width are what the user chose, and last over a restart. A page of the model
	// opens the panel too, but only until then.
	open  bool
	width float64
	// covering is set while the panel may take the place of the chat.
	covering bool
	// space is the width of the chat and the panel together, and chat and side is how
	// it was divided.
	space, chat, side float64
	// told is the tab that was told last that it is on the screen, or nil.
	told panelTab

	pressed *fluidui.Property[bool]
}

func newPanel(w *Window, tabs []panelTab) *panel {
	last, err := recent.LastPanel()
	if err != nil {
		slog.Error("read how the panel was", "err", err)
	}
	p := &panel{w: w, tabs: tabs, at: tabs[0], open: last.Open, width: last.Width, pressed: fluidui.NewProperty(false)}
	if p.width == 0 {
		p.width = panelWish
	}
	return p
}

// button opens and closes the panel.
func (p *panel) button() fluidui.Element {
	return fluidui.Toggle("Panel").Icon("panel-right").ID("panel-toggle").AccessibleName("Panel beside the chat").
		WithTooltip("Show or hide the panel (Ctrl or Cmd+J)").Small().NoShrink().
		BindChecked(p.pressed).OnChange(func(bool) { p.w.ui.Post(p.toggle) })
}

// beside returns the chat with the panel beside it.
func (p *panel) beside(chat fluidui.Element) fluidui.Element {
	p.w.uncovered.Watch(func(bool) { p.w.ui.Post(p.tell) })
	var items []fluidui.TabItem
	for _, tab := range p.tabs {
		name, icon := tab.label()
		items = append(items, fluidui.TabItem{Value: name, Text: name, Icons: fluidui.IconSlots{Leading: icon}, Children: []fluidui.Element{tab.element()}})
	}
	tabs := fluidui.NewTabs(fluidui.TabsProps{Items: items, OnChange: p.turnTo}).ID("panel-tabs").
		Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0))
	for i, trigger := range tabs.Children[0].Children {
		tabs.Children[0].Children[i] = trigger.AccessibleName(items[i].Text)
	}
	for i, child := range tabs.Children {
		if child.Widget.Kind == fluidui.TabsContentKind {
			tabs.Children[i] = child.Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0))
		}
	}
	return fluidui.NewResizable(fluidui.ResizableProps{Options: fluidui.ResizableOptions{WithHandle: true}, OnCommit: p.resized},
		chat.ID("main"),
		fluidui.FlexColumn(tabs).ID("panel").AccessibleName("Panel beside the chat").Padding(0, 12, 12, 12),
	).ID("split").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)).WithBeforeLayout(p.arrange)
}

// divide returns the widths of the chat and the panel. The one that is not shown gets 0.
func (p *panel) divide(space float64) (chat, side float64) {
	switch narrow := tooNarrow(space); {
	case narrow && p.covering:
		return 0, space
	case narrow || !p.open:
		return space, 0
	}
	side = min(max(p.width, minPanel), space-divider-minChat)
	return space - divider - side, side
}

// tooNarrow reports whether the chat and the panel do not fit beside each other.
func tooNarrow(space float64) bool { return space < minChat+divider+minPanel }

// arrange divides the present width of the window, which is 0 before the first frame. It
// runs before every layout, and must leave the split alone when nothing changed, because
// the user may be dragging its line.
func (p *panel) arrange(ui *fluidui.UI, split *fluidui.Widget) {
	space := max(ui.Viewport.W, minWindow) - sidebarWidth
	if tooNarrow(space) && !tooNarrow(p.space) {
		p.covering = false
	}
	chat, side := p.divide(space)
	same := space == p.space && chat == p.chat && side == p.side
	p.space, p.chat, p.side = space, chat, side
	p.nameTabs(ui)
	if same {
		return
	}
	share := func(width float64) float64 { return 100 * width / (chat + side) }
	shares := map[string]float64{}
	for id, width := range map[string]float64{"main": chat, "panel": side} {
		if widget, ok := ui.Lookup(id); ok {
			widget.Hidden = width == 0
		}
		if width > 0 {
			shares[id] = share(width)
		}
	}
	split.Resizable.Panels = nil
	if len(shares) == 2 {
		split.Resizable.Panels = map[string]fluidui.ResizablePanelOptions{"main": {MinSize: share(minChat)}, "panel": {MinSize: share(minPanel)}}
	}
	if err := ui.SetResizableLayout("split", shares); err != nil {
		ui.Post(func() { p.w.report("Show the panel", err) })
	}
	ui.Post(p.tell)
}

// nameTabs shows the names of the tabs if there is room for them. Otherwise only the tab that
// is open has its name, and the others are icons.
func (p *panel) nameTabs(ui *fluidui.UI) {
	for _, tab := range p.tabs {
		name, _ := tab.label()
		trigger, ok := ui.Lookup("panel-tabs::tab:" + name)
		if !ok {
			continue
		}
		if p.side < minNames && tab != p.at {
			trigger.Text, trigger.Tooltip = "", name
			continue
		}
		trigger.Text, trigger.Tooltip = name, ""
	}
}

// apply shows what changed in the panel at once, so that what comes next can use it.
func (p *panel) apply() {
	if split, ok := p.w.ui.Lookup("split"); ok {
		p.arrange(p.w.ui, split)
	}
	p.w.ui.Post(p.tell)
}

// resized remembers the width that the user gave the panel.
func (p *panel) resized(sizes []fluidui.ResizablePanelSize) {
	for _, size := range sizes {
		if size.ID == "panel" && p.chat > 0 {
			p.width = size.Size / 100 * (p.space - divider)
			p.save()
		}
	}
}

func (p *panel) toggle() {
	open := p.side == 0
	p.open, p.covering = open, open
	p.save()
	p.apply()
}

// bring turns to a tab and opens the panel. Unless the user asked for it, the chat stays in
// a narrow window, and so does a tab that the user is typing in.
func (p *panel) bring(tab panelTab, asked bool) {
	p.open = true
	if asked {
		p.covering = true
		p.save()
	}
	if at, ok := p.at.(typingTab); asked || !ok || !at.typing() {
		name, _ := tab.label()
		p.w.report("Show the panel", p.w.ui.SetTabsValue("panel-tabs", name))
	}
	p.apply()
}

// uncover shows the chat if the panel is in its place.
func (p *panel) uncover() {
	p.covering = false
	p.apply()
}

// refocus takes the focus along when the chat and the panel take each other's place.
func (p *panel) refocus() {
	inside := func(area string) bool {
		widget, ok := p.w.ui.Lookup(p.w.ui.Focused())
		for ok && widget.ID != area {
			widget, ok = p.w.ui.Lookup(widget.Parent)
		}
		return ok
	}
	switch {
	case p.side == 0 && p.w.chat != nil && inside("panel"):
		p.w.report("Focus", p.w.chat.prompt.Focus())
	case p.chat == 0 && inside("main"):
		name, _ := p.at.label()
		p.w.ui.FocusWidget("panel-tabs::tab:" + name)
	}
}

func (p *panel) save() {
	if err := recent.SavePanel(recent.Panel{Open: p.open, Width: p.width}); err != nil {
		slog.Error("remember the panel", "err", err)
	}
}

func (p *panel) turnTo(name string) {
	for _, tab := range p.tabs {
		if other, _ := tab.label(); other == name {
			p.at = tab
		}
	}
	p.tell()
}

// tell lets the tabs know which one is on the screen.
func (p *panel) tell() {
	p.pressed.Set(p.side > 0)
	p.refocus()
	now := p.at
	if p.side == 0 || !p.w.uncovered.Get() {
		now = nil
	}
	if now == p.told {
		return
	}
	last := p.told
	p.told = now
	if last != nil {
		last.hidden()
	}
	if now != nil {
		now.shown()
	}
}

func (p *panel) follow(c *chatView) {
	for _, tab := range p.tabs {
		tab.follow(c)
	}
}

func (p *panel) close() {
	for _, tab := range p.tabs {
		tab.close()
	}
}
