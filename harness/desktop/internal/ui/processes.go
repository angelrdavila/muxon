package ui

import (
	"fmt"
	"slices"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

const (
	processesWidth  = 420
	processesInside = processesWidth - 32
)

// processMenu shows how many processes a session keeps running. It is hidden when there
// are none, and opens to what they are, each with a button that stops it.
type processMenu struct {
	c     *chatView
	label *fluidui.Property[string]
	any   *fluidui.Property[bool]
	shown []app.Process
}

func newProcessMenu(c *chatView) *processMenu {
	return &processMenu{c: c, label: fluidui.NewProperty(""), any: fluidui.NewProperty(false)}
}

func (m *processMenu) element() fluidui.Element {
	return fluidui.FlexRow(
		fluidui.Button("").BindText(m.label).Icon("activity").ID("processes").Variant(fluidui.Ghost).Small().NoShrink().Trigger("processes-open"),
		fluidui.NewPopover(fluidui.PopoverProps{Title: "Processes", Options: fluidui.PopoverOptions{AnchorID: "processes", Align: fluidui.PopoverEnd}},
			fluidui.NewScrollArea(fluidui.ScrollAreaProps{}, m.rows()).ID("processes-list").Width(fluidui.Px(processesInside)).MaxHeight(fluidui.Px(320)),
		).ID("processes-open").WithBounds(fluidui.Rect{W: processesWidth}),
	).NoShrink().BindVisible(m.any)
}

func (m *processMenu) rows() fluidui.Element {
	rows := make([]fluidui.Element, len(m.shown))
	for i, p := range m.shown {
		stop := fluidui.Button("Stop").ID(fmt.Sprint("process-stop-", i)).AccessibleName("Stop " + p.Name).Variant(fluidui.Outline).Small().NoShrink().
			OnClick(func() { m.c.w.report("Stop the process", m.c.session.StopProcess(p.Name)) })
		if p.Stopping {
			stop = fluidui.Text("Stopping…").FontSize(12).Muted().NoShrink()
		}
		rows[i] = fluidui.FlexRow(
			fluidui.FlexColumn(
				fluidui.Text(p.Name).FontSize(13).Weight(600).Truncate().Fluid(),
				fluidui.Text(p.Command).FontSize(12).Truncate().Fluid(),
				fluidui.Text(p.Place).FontSize(12).Muted().Truncate().Fluid(),
			).Gap(2).Grow(1).Basis(fluidui.Px(0)),
			stop,
		).Fluid().Gap(12).Align(fluidui.AlignCenter)
	}
	return fluidui.FlexColumn(rows...).ID("processes-rows").Fluid().Gap(12).Padding(4, 14, 4, 4)
}

// draw shows what runs now. The elements must be in the window.
func (m *processMenu) draw() {
	list := m.c.session.Processes()
	if slices.Equal(list, m.shown) {
		return
	}
	m.shown = list
	ui := m.c.w.ui
	if len(list) == 0 {
		m.c.w.report("Close the processes", ui.CloseOverlay("processes-open"))
	}
	m.label.Set(app.DescribeProcesses(list))
	m.any.Set(len(list) > 0)
	m.c.w.report("Show the processes", ui.RemoveTree("processes-rows"))
	m.c.w.report("Show the processes", ui.AddChildTree("processes-list", m.rows()))
}
