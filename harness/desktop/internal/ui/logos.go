package ui

import (
	"bytes"
	"errors"
	"image/color"
	"strings"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// logo is the picture of a provider. Without a bitmap it is the first letter of its title.
type logo struct {
	title  string
	bitmap *fluidui.Bitmap
}

// logos are the pictures of the providers, by their ID. It reads files, so it does not belong
// on the UI thread. A provider whose picture can't be shown still has a letter, and is in
// failed.
func logos(providers []app.ProviderInfo) (found map[string]logo, failed map[string]error) {
	found, failed = map[string]logo{}, map[string]error{}
	for _, p := range providers {
		bitmap, err := readLogo(p)
		if err != nil {
			failed[p.ID] = err
		}
		found[p.ID] = logo{title: p.Title, bitmap: bitmap}
	}
	return found, failed
}

func readLogo(p app.ProviderInfo) (*fluidui.Bitmap, error) {
	data, err := p.Logo()
	if data == nil || err != nil {
		return nil, err
	}
	bitmap, err := fluidui.DecodeBitmap(bytes.NewReader(data))
	if err != nil {
		return nil, errors.New("the logo of " + p.Title + " is not a picture that muxon can show: " + err.Error())
	}
	return bitmap, nil
}

func (l logo) letter() string {
	first, _ := utf8.DecodeRuneInString(strings.TrimSpace(l.title))
	if first == utf8.RuneError {
		return "?"
	}
	return strings.ToUpper(string(first))
}

func (l logo) paint(r *fluidui.Renderer, b fluidui.Rect) {
	if l.bitmap != nil && r.DrawBitmap(b, l.bitmap, fluidui.ImageContain, 0) == nil {
		return
	}
	ink := color.NRGBAModel.Convert(r.Theme.MutedForeground).(color.NRGBA)
	back := ink
	back.A /= 5
	r.Fill(b, b.H/4, back)
	r.Text(b, l.letter(), b.H*0.7, 600, ink, true)
}
