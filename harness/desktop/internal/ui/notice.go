package ui

import "github.com/wailsapp/wails/v3/pkg/fluidui"

// notice is a message at the top of a tab about the page below it.
type notice struct {
	text            *fluidui.Property[string]
	shown, canRetry *fluidui.Property[bool]
}

func newNotice() notice {
	return notice{text: fluidui.NewProperty(""), shown: fluidui.NewProperty(false), canRetry: fluidui.NewProperty(false)}
}

// element returns the message with its buttons. The IDs start with the name of the tab.
func (n notice) element(tab string, retry func()) fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.Text("").BindText(n.text).ID(tab+"-notice").FontSize(13).Fluid(),
		fluidui.FlexRow(
			fluidui.Button("Try again").ID(tab+"-retry").Variant(fluidui.Outline).Small().OnClick(retry).BindVisible(n.canRetry),
			fluidui.Button("Hide").ID(tab+"-hide-notice").AccessibleName("Hide this message").Variant(fluidui.Ghost).Small().OnClick(func() { n.say("", false) }),
		).Gap(8),
	).Fluid().NoShrink().Gap(6).BindVisible(n.shown)
}

// say shows a message, or none if text is empty.
func (n notice) say(text string, canRetry bool) {
	n.text.Set(text)
	n.shown.Set(text != "")
	n.canRetry.Set(canRetry)
}
