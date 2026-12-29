// Package ui draws the desktop app. It is the only package that uses FluidUI.
package ui

import (
	"log/slog"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/window"
)

// Options configures the app.
type Options struct {
	Version string
}

// Window is the app's window. Its fields belong to the UI thread.
type Window struct {
	opt Options
	ui  *fluidui.UI
}

// NewWindow returns a window that is not on screen yet.
func NewWindow(opt Options) *Window {
	return &Window{opt: opt}
}

// Run shows the window and returns when the user closes it.
func Run(opt Options) error {
	w := NewWindow(opt)
	desktop := application.New(application.Options{
		Name:   "muxon",
		Logger: slog.Default(),
		Mac:    application.MacOptions{ApplicationShouldTerminateAfterLastWindowClosed: true},
	})
	desktop.Window.NewFluidUIWindow(application.FluidUIWindowOptions{
		Title: "muxon", Width: 1280, Height: 820, MinWidth: 760, MinHeight: 480,
		Content: window.Content(w.content, window.WithView(func(v *window.View) { w.ui = v.UI })),
	})
	return desktop.Run()
}

func (w *Window) content() fluidui.Element {
	return fluidui.FlexRow(w.sidebar(), w.welcome())
}

func (w *Window) sidebar() fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			fluidui.Text("muxon").FontSize(16).Weight(700),
			fluidui.Text(w.opt.Version).FontSize(12).Muted(),
		).Gap(8).Align(fluidui.AlignCenter),
	).ID("sidebar").Width(fluidui.Px(240)).NoShrink().Gap(12).Padding(16).
		Background(fluidui.Paint{Theme: fluidui.ColorSidebar})
}

func (w *Window) welcome() fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.NewEmpty("Open a project", fluidui.EmptyProps{Description: "muxon reads and changes the files in one folder.", Icon: "folder-open"}).ID("welcome"),
	).ID("main").Grow(1).Basis(fluidui.Px(0)).Center()
}
