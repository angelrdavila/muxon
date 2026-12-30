package ui

import (
	"fmt"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

var tones = map[state.Tone]fluidui.Tone{
	state.Plain: fluidui.ToneMuted, state.Good: fluidui.ToneSuccess, state.Warning: fluidui.ToneWarning, state.Bad: fluidui.ToneDestructive,
}

// statusLine shows what a session does and what it has used.
type statusLine struct {
	c                        *chatView
	headline, usage, details *fluidui.Property[string]
	waiting, calm            *fluidui.Property[bool]
	// running counts the processes in the background, and some is whether there are any.
	running *fluidui.Property[string]
	some    *fluidui.Property[bool]
}

func newStatusLine(c *chatView) *statusLine {
	return &statusLine{
		c:        c,
		headline: fluidui.NewProperty(""), usage: fluidui.NewProperty(""), details: fluidui.NewProperty(""),
		waiting: fluidui.NewProperty(false), calm: fluidui.NewProperty(true),
		running: fluidui.NewProperty(""), some: fluidui.NewProperty(false),
	}
}

func (l *statusLine) element() fluidui.Element {
	usage := fluidui.Button("").BindText(l.usage).ID("usage").Variant(fluidui.Ghost).Small().Trigger("usage-details").Grow(1).Basis(fluidui.Px(0))
	usage.Widget.LabelStart = true
	return fluidui.FlexRow(
		fluidui.Text("").BindText(l.headline).ID("status").FontSize(13).Weight(600).NoShrink().BindVisible(l.calm),
		fluidui.Button("Waiting for you").Icon("message-circle-question").ID("status-waiting").Tone(fluidui.ToneWarning).
			Small().NoShrink().OnClick(l.c.showRequest).BindVisible(l.waiting),
		fluidui.Button("").BindText(l.running).Icon("terminal").ID("status-running").WithTooltip("Show what runs in the background").
			Variant(fluidui.Ghost).Small().NoShrink().OnClick(l.c.w.showProcess).BindVisible(l.some),
		usage,
		fluidui.NewPopover(fluidui.PopoverProps{Title: "Model and cost", Options: fluidui.PopoverOptions{AnchorID: "usage", Align: fluidui.PopoverStart}},
			fluidui.Text("").BindText(l.details).ID("usage-text").FontSize(13).Fluid(),
		).ID("usage-details").WithBounds(fluidui.Rect{W: 380}),
	).ID("status-line").Grow(1).Basis(fluidui.Px(0)).Gap(12).Align(fluidui.AlignCenter)
}

// draw shows the present status. The elements must be in the window.
func (l *statusLine) draw() {
	status := l.c.chat.Status()
	text, tone := status.Headline()
	l.headline.Set(text)
	l.waiting.Set(status.Waiting)
	l.calm.Set(!status.Waiting)
	live := len(l.c.session.LiveProcesses())
	l.running.Set(fmt.Sprintf("%d running", live))
	l.some.Set(live > 0)
	if widget, ok := l.c.w.ui.Lookup("status"); ok {
		widget.Tone = tones[tone]
	}
	use := state.InUse(status, l.c.session.Connection(), l.c.connecting)
	l.usage.Set(usageText(use.Status(), status.Usage))
	l.details.Set(usageDetails(use, status.Usage))
	l.c.picker.draw(use)
	l.c.w.models.using.Set(use.Sentence())
}

// usageText is the model, and what the session used once it has used something.
func usageText(model string, usage app.Usage) string {
	parts := []string{model}
	if usage.ContextWindow > 0 {
		parts = append(parts, fmt.Sprintf("%d%% of context", 100*usage.ContextTokens/usage.ContextWindow))
	}
	if usage.InputTokens+usage.OutputTokens > 0 || usage.Unpriced > 0 {
		parts = append(parts, usage.Tokens(), usage.Cost())
	}
	return strings.Join(parts, " · ")
}

// usageDetails explains the parts of [usageText].
func usageDetails(use state.ModelInUse, usage app.Usage) string {
	lines := []string{use.Status()}
	if use.Connecting == "" && use.Name != "" {
		lines = append(lines, "Price of the model: "+use.Price)
	}
	if use.Next != "" {
		lines = append(lines, "The next goal uses "+use.Next+".")
	}
	if usage.ContextWindow > 0 {
		lines = append(lines, fmt.Sprintf("The conversation takes %s of the %s tokens that the model can read.",
			app.FormatTokens(usage.ContextTokens), app.FormatTokens(usage.ContextWindow)))
	}
	lines = append(lines, "Used in this session: "+usage.Tokens()+" tokens, "+usage.Cost())
	if usage.Unpriced > 0 {
		lines = append(lines, "The cost leaves out calls whose price muxon does not know.")
	}
	return strings.Join(lines, "\n")
}
