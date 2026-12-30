package browser

import (
	"context"
	"fmt"
	"strings"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/runtime"

	"github.com/PLACEHOLDER/muxon/harness/internal/picture"
)

// maxFlaws is how many lines [View.Layout] has at most.
const maxFlaws = 8

// flaw is something that page.js found wrong with where things are on a page.
type flaw struct {
	Kind string `json:"kind"`
	On   thing  `json:"on"`
	// Size and Room are in pixels: how much there is, or sticks out, and how much fits.
	Size int    `json:"size"`
	Room int    `json:"room"`
	By   *thing `json:"by"`
}

// thing is an element as whoever wrote the page can find it.
type thing struct {
	Tag     string `json:"tag"`
	ID      string `json:"id"`
	Classes string `json:"classes"`
	Text    string `json:"text"`
}

func (t thing) tag() string {
	var b strings.Builder
	b.WriteString("<" + plainWord(t.Tag))
	if t.ID != "" {
		b.WriteString(" id=" + quote(t.ID))
	}
	if t.Classes != "" {
		b.WriteString(" class=" + quote(t.Classes))
	}
	return b.String() + ">"
}

// place says which element a flaw is about. The same flaw in many rows has the same place.
func (f flaw) place() string { return f.Kind + f.On.tag() }

func (f flaw) String() string {
	by := ""
	if f.By != nil {
		by = ", for example " + f.By.tag()
	}
	switch f.Kind {
	case "sideways":
		if f.By != nil {
			by = ". The first thing that sticks out is " + f.By.tag()
		}
		return fmt.Sprintf("The page scrolls sideways: it is %d pixels wide in a window of %d%s", f.Size, f.Room, by)
	case "wide", "tall":
		return fmt.Sprintf("The content of %s sticks out of it by %d pixels, because it is too %s for its %d pixels%s", f.On.tag(), f.Size, f.Kind, f.Room, by)
	}
	return fmt.Sprintf("The text %s in %s is cut off: only %d of its %d pixels are visible", quote(f.On.Text), f.On.tag(), f.Room, f.Size)
}

// describe returns a line for each place that has a flaw.
func describe(flaws []flaw) []string {
	count := map[string]int{}
	var first []flaw
	for _, f := range flaws {
		if count[f.place()]++; count[f.place()] == 1 {
			first = append(first, f)
		}
	}
	var lines []string
	for i, f := range first {
		if i == maxFlaws {
			lines = append(lines, fmt.Sprintf("and %d more", len(first)-i))
			break
		}
		line := f.String()
		if n := count[f.place()]; n > 1 {
			line += fmt.Sprintf(". %d of these have the same problem", n)
		}
		lines = append(lines, line)
	}
	return lines
}

// Inspect looks at the page in a window of a size, in pixels. The view has what is wrong
// with its layout, and a picture of the page from its start, which is taller than the
// window when the page is. It has no outline. The window keeps its width afterwards.
func (b *Browser) Inspect(ctx context.Context, approve Approve, width, height int) (View, error) {
	return b.use(ctx, approve, func(a *action, t sight) (View, error) {
		if err := a.resize(width, height); err != nil {
			return View{}, err
		}
		flaws, below, whole := a.measure(t)
		if below > 0 {
			if err := a.resize(width, max(height, min(height+below, picture.MaxSide))); err != nil {
				return View{}, err
			}
		}
		before := a.e.elsewhere(a.ctx)
		shot, err := a.shoot()
		if err != nil {
			return View{}, err
		}
		view, err := b.show(a, func(*outline, int) (string, error) { return "", nil })
		if err != nil {
			return View{}, err
		}
		view.Picture, view.Layout, view.Outline = shot, describe(flaws), ""
		if !whole {
			view.Unfinished = strings.TrimSpace(view.Unfinished + " A part of the page did not answer, so its layout was not checked.")
		}
		if len(view.Outside) == 0 {
			view.Outside = before
		}
		return view, nil
	})
}

// resize changes the window of the current tab and waits until the page is quiet.
func (a *action) resize(width, height int) error {
	t, err := a.ready()
	if err != nil {
		return err
	}
	if _, err := call(a.ctx, a.e.conn, t.session, emulation.SetDeviceMetricsOverride, emulation.SetDeviceMetricsOverrideParams{
		Width: int64(width), Height: int64(height), DeviceScaleFactor: 1,
	}); err != nil {
		return a.failed(err)
	}
	return a.settle(nil)
}

// measure returns what is wrong with the layout of a page and the frames in it, and how
// much of the longest of them is below the window. whole is false when one did not answer.
func (a *action) measure(t sight) (flaws []flaw, below int, whole bool) {
	var asked []pending[runtime.EvaluateResult]
	for _, p := range a.e.places(t.id) {
		asked = append(asked, send(a.e.conn, p.session, runtime.Evaluate, runtime.EvaluateParams{
			Expression: "({ flaws: muxon.layout(), below: Math.ceil(muxon.below()) })", ContextID: p.id, ReturnByValue: yes(),
		}))
	}
	ctx, cancel := context.WithTimeout(a.ctx, answerLimit)
	defer cancel()
	whole = len(asked) > 0
	for _, p := range asked {
		var part struct {
			Flaws []flaw `json:"flaws"`
			Below int    `json:"below"`
		}
		answer, err := p.wait(ctx)
		if err != nil || answer.ExceptionDetails != nil || answer.Result == nil || unmarshal(answer.Result.Value, &part) != nil {
			whole = false
			continue
		}
		flaws, below = append(flaws, part.Flaws...), max(below, part.Below)
	}
	return flaws, below, whole
}
