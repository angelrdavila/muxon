package ui

import (
	_ "embed"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

//go:generate go run ./genicon

//go:embed assets/mark.svg
var logoMark []byte

// logoIcon is the mark as pixels, for the icon of the window and the taskbar.
//
//go:embed assets/icon.png
var logoIcon []byte

// appMark returns the mark beside the wordmark. Its currentColor follows the theme,
// so it reads on a light and on a dark background.
func appMark() fluidui.Element {
	bitmap, err := fluidui.DecodeSVG(logoMark)
	if err != nil {
		// The mark is part of the app and was rendered at build time, so this
		// cannot happen; the wordmark alone is still readable.
		return fluidui.NewEmpty("", fluidui.EmptyProps{})
	}
	return fluidui.NewImage(fluidui.ImageProps{Image: bitmap, Fit: fluidui.ImageContain}).
		ID("logo").AccessibleName("muxon").Width(fluidui.Px(22)).Height(fluidui.Px(22)).NoShrink()
}
