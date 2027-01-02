package ui

import (
	"fmt"
	"image/color"
	"math"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	contextWidth  = 380
	contextInside = contextWidth - 32
)

// contextMeter is a ring that shows how full the context of the model is. A click opens
// what it is filled with. Its fields belong to the UI thread.
type contextMeter struct {
	share float64
	open  bool
	// label is what a screen reader says for the ring.
	label   *fluidui.Property[string]
	summary *fluidui.Property[string]
	model   *fluidui.Property[string]
	known   *fluidui.Property[bool]
	parts   []*contextRow
}

// contextRow is a part of the context in the popover.
type contextRow struct {
	name string
	// fill is how much of the used context the part is, from 0 to 1.
	fill   float64
	tokens *fluidui.Property[string]
	part   *fluidui.Property[string]
	some   *fluidui.Property[bool]
}

func newContextMeter() *contextMeter {
	m := &contextMeter{
		label: fluidui.NewProperty(""), summary: fluidui.NewProperty(""), model: fluidui.NewProperty(""), known: fluidui.NewProperty(false),
	}
	for _, part := range (app.Usage{}).ContextParts() {
		m.parts = append(m.parts, &contextRow{
			name: part.Name, tokens: fluidui.NewProperty(""), part: fluidui.NewProperty(""), some: fluidui.NewProperty(false),
		})
	}
	m.draw(app.Usage{})
	return m
}

func (m *contextMeter) element() fluidui.Element {
	ring := fluidui.Button("").BindText(m.label).ID("context").Variant(fluidui.Ghost).Trigger("context-parts").
		WithTooltip("Show what fills the context of the model").Width(fluidui.Px(28)).Height(fluidui.Px(28)).NoShrink()
	ring.Widget.PaintControl = m.paint
	rows := []fluidui.Element{
		fluidui.Text("Context").FontSize(13).Weight(600),
		fluidui.Text("").BindText(m.summary).ID("context-summary").FontSize(13),
		fluidui.Text("").BindText(m.model).ID("context-model").FontSize(12).Muted().Truncate().BindVisible(m.known),
	}
	for i, row := range m.parts {
		rows = append(rows, row.element(fmt.Sprintf("context-part-%d", i)))
	}
	rows = append(rows, fluidui.Text(app.ContextEstimated).FontSize(12).Muted().BindVisible(m.known))
	return fluidui.FlexRow(ring,
		fluidui.NewPopover(fluidui.PopoverProps{
			Options:      fluidui.PopoverOptions{AnchorID: "context", Side: fluidui.PopoverTop, Align: fluidui.PopoverEnd},
			OnOpenChange: func(open bool) { m.open = open },
		}, fluidui.FlexColumn(rows...).Gap(8).WithBounds(fluidui.Rect{X: 16, Y: 16, W: contextInside})).
			ID("context-parts").WithBounds(fluidui.Rect{W: contextWidth}),
	).NoShrink()
}

func (row *contextRow) element(id string) fluidui.Element {
	return fluidui.FlexRow(
		fluidui.Text(row.name).FontSize(12).Grow(1).Basis(fluidui.Px(0)),
		fluidui.NewCustom(row.paint).Width(fluidui.Px(60)).Height(fluidui.Px(4)).NoShrink(),
		fluidui.Text("").BindText(row.tokens).ID(id+"-tokens").FontSize(12).Width(fluidui.Px(48)).TextAlign(fluidui.TextAlignEnd).NoShrink(),
		fluidui.Text("").BindText(row.part).FontSize(12).Muted().Width(fluidui.Px(58)).TextAlign(fluidui.TextAlignEnd).NoShrink(),
	).ID(id).Width(fluidui.Px(contextInside)).Gap(8).Align(fluidui.AlignCenter).BindVisible(row.some)
}

// draw shows the context of the last model call.
func (m *contextMeter) draw(use app.Usage) {
	m.share = use.ContextShare()
	m.known.Set(use.ContextWindow > 0)
	m.summary.Set(use.ContextSummary())
	m.label.Set("Context: " + use.ContextSummary())
	m.model.Set(use.Model)
	for i, part := range use.ContextParts() {
		row := m.parts[i]
		row.fill = float64(part.Tokens) / float64(max(use.ContextTokens, 1))
		row.tokens.Set(app.FormatTokens(part.Tokens))
		row.part.Set(app.FormatShare(float64(part.Tokens) / float64(max(use.ContextWindow, 1))))
		row.some.Set(part.Tokens > 0)
	}
}

func (m *contextMeter) paint(r *fluidui.Renderer, w *fluidui.Widget, s fluidui.ControlState) bool {
	b := w.Bounds
	if s.Hovered || s.Pressed || m.open {
		r.Fill(b, 6, r.Theme.Accent)
	}
	if s.Focused {
		r.Border(b, 6, 2, r.Theme.Ring)
	}
	x, y := b.X+b.W/2, b.Y+b.H/2
	paintRing(r, x, y, 1, r.Theme.Border)
	paintRing(r, x, y, m.share, r.Theme.Foreground)
	return true
}

// paintRing draws share of a ring around a point, clockwise from the top.
func paintRing(r *fluidui.Renderer, x, y, share float64, ink color.Color) {
	const outer, inner, whole = 8, 5.5, 64
	steps := int(math.Ceil(whole * share))
	corner := func(radius float64, step int) [2]float64 {
		angle := (float64(step)/float64(max(steps, 1))*share*2 - 0.5) * math.Pi
		return [2]float64{x + radius*math.Cos(angle), y + radius*math.Sin(angle)}
	}
	for from := 0; from < steps; from += whole / 2 {
		to := min(from+whole/2, steps)
		var points [][2]float64
		for i := from; i <= to; i++ {
			points = append(points, corner(outer, i))
		}
		for i := to; i >= from; i-- {
			points = append(points, corner(inner, i))
		}
		r.Polygon(points, ink)
	}
}

func (row *contextRow) paint(r *fluidui.Renderer, b fluidui.Rect) {
	r.Fill(b, b.H/2, r.Theme.Border)
	if row.fill > 0 {
		b.W = max(b.W*min(row.fill, 1), b.H)
		r.Fill(b, b.H/2, r.Theme.Foreground)
	}
}
