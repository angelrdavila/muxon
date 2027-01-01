package ui

import (
	"log/slog"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// documentsView shows the documents of all projects over the chat. Its fields belong to the UI
// thread.
type documentsView struct {
	*docsView
	viewer app.DocumentViewer
	isOpen *fluidui.Property[bool]
}

func newDocumentsView(w *Window) *documentsView {
	return &documentsView{docsView: newDocsView(w, "documents"), isOpen: fluidui.NewProperty(false)}
}

func (v *documentsView) element() fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			fluidui.Text("Documents of all projects").FontSize(16).Weight(700).Grow(1),
			fluidui.Button("Close").Icon("x").ID("documents-close").AccessibleName("Close the documents").Variant(fluidui.Ghost).Small().OnClick(v.leave),
		).Align(fluidui.AlignCenter).NoShrink(),
		v.docsView.element(),
	).ID("documents-view").Grow(1).Basis(fluidui.Px(0)).Gap(12).Padding(12, 16, 16, 16)
}

// show opens the list over the chat.
func (v *documentsView) show() {
	if v.isOpen.Get() {
		v.showList()
		return
	}
	v.w.settings.hide()
	v.reset(&v.viewer, v.w.scope())
	v.list("", true)
	v.isOpen.Set(true)
	v.w.cover()
	v.onScreen = true
	v.showList()
}

// hide shows the chat again.
func (v *documentsView) hide() {
	if !v.isOpen.Get() {
		return
	}
	v.hidden()
	v.isOpen.Set(false)
	v.w.cover()
}

func (v *documentsView) leave() {
	v.hide()
	v.w.ui.Post(func() {
		if v.w.chat != nil {
			v.w.showPrompt()
		}
	})
}

// close ends the addresses of the documents, because the window closes.
func (v *documentsView) close() {
	if err := v.viewer.Close(); err != nil {
		slog.Error("close the documents", "err", err)
	}
}
