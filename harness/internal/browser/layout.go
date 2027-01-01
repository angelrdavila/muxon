package browser

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/runtime"

	"github.com/angelrdavila/muxon/harness/internal/picture"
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
	// Value and Needs are the size of a small text on the screen and the one that it was
	// given, or the contrast of a pale text and the one that it needs.
	Value float64 `json:"value"`
	Needs float64 `json:"needs"`
	// Colors are those of a pale text and of what is behind it.
	Colors []string `json:"colors"`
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
func (f flaw) place() string { return f.Kind + f.On.tag() + strings.Join(f.Colors, " ") }

func (f flaw) String() string {
	by := ""
	if f.By != nil {
		by = ", for example " + f.By.tag()
	}
	text := fmt.Sprintf("The text %s in %s", quote(f.On.Text), f.On.tag())
	switch f.Kind {
	case "sideways":
		if f.By != nil {
			by = ". The first thing that sticks out is " + f.By.tag()
		}
		return fmt.Sprintf("The page scrolls sideways: it is %d pixels wide in a window of %d%s", f.Size, f.Room, by)
	case "wide", "tall":
		return fmt.Sprintf("The content of %s sticks out of it by %d pixels, because it is too %s for its %d pixels%s", f.On.tag(), f.Size, f.Kind, f.Room, by)
	case "small":
		if f.Value < 0.95*f.Needs {
			by = fmt.Sprintf(", because what it is in shrinks its %.4g pixels", f.Needs)
		}
		return fmt.Sprintf("%s is too small to read: its size on the screen is %.1f pixels%s", text, f.Value, by)
	case "pale":
		return fmt.Sprintf("%s is hard to read: %s has a contrast of %.1f to 1, and a text of this size needs %.2g to 1", text, strings.Join(f.Colors, " on "), f.Value, f.Needs)
	case "covered":
		if f.By != nil {
			by = " by " + f.By.tag()
		}
		return text + " is covered" + by
	case "collision":
		if f.By != nil {
			by = fmt.Sprintf(" %s in %s", quote(f.By.Text), f.By.tag())
		}
		return text + " is drawn on the text" + by
	}
	return fmt.Sprintf("%s is cut off: only %d of its %d pixels are visible", text, f.Room, f.Size)
}

// describe returns a line for each place that has a flaw.
func describe(flaws []flaw) []string {
	count, kinds := map[string]int{}, map[string]int{}
	var first []flaw
	// rank is how many places before have a flaw of the same kind.
	rank := map[string]int{}
	for _, f := range flaws {
		if count[f.place()]++; count[f.place()] == 1 {
			rank[f.place()] = kinds[f.Kind]
			kinds[f.Kind]++
			first = append(first, f)
		}
	}
	// When not all fit, each kind gets a line before one of them gets the next.
	more := len(first) - maxFlaws
	if more > 0 {
		slices.SortStableFunc(first, func(a, b flaw) int { return rank[a.place()] - rank[b.place()] })
		first = first[:maxFlaws]
	}
	var lines []string
	for _, f := range first {
		line := f.String()
		if n := count[f.place()]; n > 1 {
			line += fmt.Sprintf(". %d of these have the same problem", n)
		}
		lines = append(lines, line)
	}
	if more > 0 {
		lines = append(lines, fmt.Sprintf("and %d more", more))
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
		flaws, below, whole := a.measure(t, "layout")
		if below > 0 {
			if err := a.resize(width, max(height, min(height+below, picture.MaxSide))); err != nil {
				return View{}, err
			}
		}
		unclear, _, answered := a.measure(t, "legible")
		flaws, whole = append(flaws, unclear...), whole && answered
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

// measure returns what a check of page.js finds wrong with a page and the frames in it, and
// how much of the longest of them is below the window. whole is false when one did not answer.
func (a *action) measure(t sight, check string) (flaws []flaw, below int, whole bool) {
	var asked []pending[runtime.EvaluateResult]
	for _, p := range a.e.places(t.id) {
		asked = append(asked, send(a.e.conn, p.session, runtime.Evaluate, runtime.EvaluateParams{
			Expression: "({ flaws: muxon." + check + "(), below: Math.ceil(muxon.below()) })", ContextID: p.id, ReturnByValue: yes(),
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
			slog.Warn("a part of a page was not checked", "check", check, "err", err)
			whole = false
			continue
		}
		flaws, below = append(flaws, part.Flaws...), max(below, part.Below)
	}
	return flaws, below, whole
}
