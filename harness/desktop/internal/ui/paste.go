package ui

import (
	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// promptField is the ID of the text field in the prompt.
const promptField = "prompt::input"

// pasteInPrompt handles the paste shortcut in the prompt, where a copied picture can go as
// well. The Paste command of the menu sends the same key. It reports whether it did.
func (w *Window) pasteInPrompt(key fluidui.Key, mods fluidui.Modifiers) bool {
	if key != fluidui.KeyV || !mods.Control && !mods.Meta || mods.Alt || w.chat == nil || w.ui.Focused() != promptField {
		return false
	}
	w.chat.attachments.paste()
	return true
}

// paste adds what the user copied to the prompt. Text goes in at once. The system is asked
// for pictures only when there is no text that rules them out.
func (a *attachments) paste() {
	a.c.w.ui.ReadClipboardText(func(text string, err error) {
		if err != nil {
			text = ""
		}
		if app.OnlyText(text) {
			a.pasteText()
			return
		}
		a.load("Paste", func() ([]app.Attachment, error) {
			text, pictures, err := a.c.session.Paste(a.c.ctx, text)
			if text != "" {
				a.c.post(a.pasteText)
			}
			return pictures, err
		})
	})
}

// pasteText lets FluidUI paste the text, unless the user went to another field meanwhile.
func (a *attachments) pasteText() {
	if ui := a.c.w.ui; ui.Focused() == promptField {
		a.c.w.report("Paste", ui.Paste(promptField))
	}
}
