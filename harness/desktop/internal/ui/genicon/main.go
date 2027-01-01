// Command genicon renders assets/mark.svg into assets/icon.png, the icon that the
// system shows in the taskbar, the dock and the window. The mark's currentColor
// becomes a middle gray that reads on a light and on a dark background.
//
// Run it with go generate in the ui package after changing the mark.
package main

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	mark, err := os.ReadFile("assets/mark.svg")
	if err != nil {
		return err
	}
	mark = bytes.ReplaceAll(mark, []byte("currentColor"), []byte("#8A8880"))
	bitmap, err := fluidui.DecodeSVG(mark)
	if err != nil {
		return fmt.Errorf("render the mark: %w", err)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, bitmap.Pixels()); err != nil {
		return err
	}
	name := "assets/icon.png"
	if err := os.WriteFile(name, out.Bytes(), 0o644); err != nil {
		return err
	}
	w, h := bitmap.Size()
	fmt.Println(strings.TrimSpace(fmt.Sprintf("wrote %s (%d×%d)", name, w, h)))
	return nil
}
