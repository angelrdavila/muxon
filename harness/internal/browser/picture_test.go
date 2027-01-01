package browser

import (
	"bytes"
	"fmt"
	"image/color"
	"image/png"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/picture"
)

// picture takes a picture and returns the color at a place in it.
func (u *user) picture(ref string) (*Picture, func(x, y int) color.RGBA) {
	u.Helper()
	view := u.must(u.b.Screenshot(u.Context(), u.approve, ref))
	if view.Picture == nil || view.Outline != "" {
		u.Fatalf("no picture alone in the view: %+v", view)
	}
	img, err := png.Decode(bytes.NewReader(view.Picture.PNG))
	if err != nil {
		u.Fatal(err)
	}
	size := img.Bounds()
	if size.Dx() != view.Picture.Width || size.Dy() != view.Picture.Height {
		u.Errorf("the picture has %v, not %d by %d", size, view.Picture.Width, view.Picture.Height)
	}
	if size.Dx() > picture.MaxSide || size.Dy() > picture.MaxSide || len(view.Picture.PNG) > picture.MaxBytes {
		u.Errorf("the picture has %v and %d bytes", size, len(view.Picture.PNG))
	}
	return view.Picture, func(x, y int) color.RGBA {
		return color.RGBAModel.Convert(img.At(x, y)).(color.RGBA)
	}
}

func (u *user) says(shot *Picture, wanted ...string) {
	u.Helper()
	for _, w := range wanted {
		if !strings.Contains(shot.Shows, w) {
			u.Errorf("the picture says %q, not %q", shot.Shows, w)
		}
	}
}

var (
	red   = color.RGBA{255, 0, 0, 255}
	green = color.RGBA{0, 255, 0, 255}
	blue  = color.RGBA{0, 0, 255, 255}
)

func TestScreenshotShowsWhatIsVisible(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{
		"/": `<title>Small</title><body style="margin:0;background:#0f0"><button>Go</button>`,
		"/long": `<body style="margin:0"><div style="height:3000px;background:#f00"></div>
<button disabled style="display:block;width:100%;height:100px;border:0;background:#00f">Middle</button>
<div style="height:3000px;background:#0f0"></div>`,
		"/area": `<body style="margin:0"><div style="height:300px;overflow:auto"><div style="height:2000px;background:#f00"></div>
<button style="display:block;width:100%;height:300px;border:0;background:#00f">Last</button></div>`,
		"/hidden": `<div style="height:0;overflow:hidden"><button style="width:0;height:0;padding:0;border:0" aria-label="Gone"></button></div>`,
	})
	u.open(s.URL)
	shot, at := u.picture("")
	u.shows(`Page: "Small"`)
	u.says(shot, "the whole page")
	if got := at(shot.Width-5, shot.Height-5); got != green {
		t.Errorf("the page is %v", got)
	}

	u.open(s.URL + "/long")
	middle := u.ref(`button "Middle"`)
	shot, at = u.picture("")
	u.says(shot, "only the part", "from 0, 0 of", "by 6100 pixels", "give a ref")
	if got := at(shot.Width/2, shot.Height/2); got != red {
		t.Errorf("the start of the page is %v", got)
	}
	shot, at = u.picture(middle)
	if u.last.Target != `button "Middle"` {
		t.Errorf("target = %q", u.last.Target)
	}
	top, center, bottom := at(20, 5), at(20, shot.Height/2), at(20, shot.Height-5)
	if top != red || center != blue || bottom != green {
		t.Errorf("around the button the page is %v, %v, %v", top, center, bottom)
	}
	if _, at = u.picture(""); at(20, shot.Height/2) != blue {
		t.Error("without a ref the page does not stay where it is")
	}

	u.open(s.URL + "/area")
	last := u.ref(`button "Last"`)
	shot, at = u.picture("")
	u.says(shot, "only the part", "areas that scroll")
	if got := at(100, 100); got != red {
		t.Errorf("the area is %v", got)
	}
	if _, at = u.picture(last); at(100, 150) != blue {
		t.Errorf("after scrolling the area is %v", at(100, 150))
	}
	_, err := u.b.Screenshot(t.Context(), anywhere, "e999")
	u.fails(err, "e999")
}

func TestScreenshotOfAFrame(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	s := newSite(t, map[string]string{
		"/inner": `<body style="margin:0"><div style="height:2000px;background:#f00"></div>
<button style="display:block;width:100%;height:200px;border:0;background:#00f">Inside</button>`,
	})
	other := strings.Replace(s.URL, "127.0.0.1", "localhost", 1)
	s.page("/{$}", `<body style="margin:0"><div style="height:2000px"></div><iframe style="border:0;display:block;width:100%;height:200px" src="`+other+`/inner"></iframe>`)
	u.open(s.URL)
	shot, at := u.picture(u.ref(`  button "Inside"`))
	u.says(shot, "only the part")
	found := false
	for y := 0; y < shot.Height; y += 10 {
		found = found || at(20, y) == blue
	}
	if !found {
		t.Error("the button in the frame is not in the picture")
	}
}

func TestScreenshotIsBounded(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		args []string
		page string
	}{
		"many pixels": {
			args: []string{"--window-size=3000,1000", "--force-device-scale-factor=2"},
			page: `<body style="margin:0;background:#0f0">`,
		},
		"many bytes": {
			args: []string{"--window-size=1500,1500"},
			page: `<body style="margin:0;overflow:hidden"><canvas width="1500" height="1500"></canvas><script>
const c = document.querySelector('canvas').getContext('2d'), d = c.createImageData(1500, 1500);
for (let i = 0; i < d.data.length; i++) d.data[i] = i % 4 === 3 ? 255 : Math.random() * 256;
c.putImageData(d, 0, 0);</script>`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			u := newUser(t, test.args...)
			u.open(newSite(t, map[string]string{"/": test.page}).URL)
			shot, _ := u.picture("")
			u.says(shot, "scaled down")
			if max(shot.Width, shot.Height) < picture.MaxSide/3 {
				t.Errorf("the picture is only %d by %d", shot.Width, shot.Height)
			}
		})
	}
}

func TestScreenshotWithoutAPage(t *testing.T) {
	t.Parallel()
	u := newUser(t)
	_, err := u.b.Screenshot(t.Context(), anywhere, "")
	u.fails(err, ErrNotOpen.Error())
	s := newSite(t, map[string]string{"/": `<p>Busy</p><script>setTimeout(() => { for (;;); }, 1500)</script>`})
	u.open(s.URL)
	for range 3 {
		if _, err = u.b.Screenshot(t.Context(), anywhere, ""); err != nil {
			break
		}
	}
	u.fails(err, "keeps it busy")
}

func TestShrink(t *testing.T) {
	for _, test := range []struct {
		width, height, bytes int
		want                 string
	}{
		{1280, 800, 1000, "1.00"},
		{3000, 800, 1000, "0.50"},
		{800, 6000, 1000, "0.25"},
		{1280, 800, picture.MaxBytes + 1, "0.80"},
		{1280, 800, 2 * picture.MaxBytes, "0.50"},
		{1280, 800, 100 * picture.MaxBytes, "0.25"},
	} {
		shot := &Picture{Width: test.width, Height: test.height, PNG: make([]byte, test.bytes)}
		if got := fmt.Sprintf("%.2f", shrink(shot)); got != test.want {
			t.Errorf("shrink(%d, %d, %d bytes) = %s, want %s", test.width, test.height, test.bytes, got, test.want)
		}
	}
}
