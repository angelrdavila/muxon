package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image/png"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"

	"github.com/angelrdavila/muxon/harness/internal/picture"
)

const (
	// maxShots is how often a picture is taken until it is small enough.
	maxShots = 4
	// pictureLimit bounds taking a picture.
	pictureLimit = 15 * time.Second
)

var errNoPicture = fmt.Errorf("the browser took no picture within %s. Read returns the page as text", pictureLimit)

// Picture is what a person sees of a page.
type Picture struct {
	PNG []byte
	// Width and Height are in pixels of the picture, which can be scaled down.
	Width, Height int
	// Shows says which part of the page is in the picture, and Whole whether it is all.
	Shows string
	Whole bool
}

// Screenshot takes a picture of what is visible of the page. With a reference, the page
// is scrolled to that element first. The view has the picture and no outline.
func (b *Browser) Screenshot(ctx context.Context, approve Approve, ref string) (View, error) {
	return b.use(ctx, approve, func(a *action, t sight) (View, error) {
		target := ""
		if ref != "" {
			now, err := a.look(t, b.refs)
			if err != nil {
				return View{}, err
			}
			el, err := a.named(now, ref)
			if err != nil {
				return View{}, err
			}
			_, err = el.ask("reveal")
			a.letGo(el.doc)
			if err != nil {
				return View{}, err
			}
			target, _ = el.line.show()
		}
		if err := a.settle(nil); err != nil {
			return View{}, err
		}
		before := a.e.elsewhere(a.ctx)
		shot, err := a.shootClean(b.refs)
		if err != nil {
			return View{}, err
		}
		view, err := b.show(a, func(*outline, int) (string, error) { return "", nil })
		if err != nil {
			return View{}, err
		}
		view.Target, view.Picture, view.Outline = target, shot, ""
		if len(view.Outside) == 0 {
			view.Outside = before
		}
		return view, nil
	})
}

// shootClean is shoot for a page that shows no secret, before and after.
func (a *action) shootClean(r *refs) (*Picture, error) {
	if err := a.picturable(r); err != nil {
		return nil, err
	}
	shot, err := a.shoot()
	if err != nil {
		return nil, err
	}
	return shot, a.picturable(r)
}

// shoot takes a picture of what is visible in the current tab.
func (a *action) shoot() (*Picture, error) {
	t, err := a.ready()
	switch {
	case err != nil:
		return nil, err
	case t.stuck:
		return nil, errStuck
	case t.coming != "" || !t.ready:
		return nil, errComing
	}
	ctx, cancel := context.WithTimeoutCause(a.ctx, pictureLimit, errNoPicture)
	defer cancel()
	size, err := call(ctx, a.e.conn, t.session, page.GetLayoutMetrics, cdp.Empty{})
	if err != nil || size.CSSVisualViewport == nil || size.CSSContentSize == nil {
		return nil, a.noPicture()
	}
	seen, whole := size.CSSVisualViewport, size.CSSContentSize
	clip := page.Viewport{X: seen.PageX, Y: seen.PageY, Width: seen.ClientWidth, Height: seen.ClientHeight, Scale: 1}
	var shot *Picture
	for range maxShots {
		if shot, err = a.capture(ctx, t, clip); err != nil {
			return nil, a.noPicture()
		}
		fits := shrink(shot)
		if fits == 1 {
			break
		}
		clip.Scale *= fits
	}
	if shrink(shot) != 1 {
		return nil, errors.New("the picture of the page is too large. Read returns the page as text")
	}
	shot.Shows, shot.Whole = "It shows the whole page.", !a.hides(ctx, t)
	if !shot.Whole {
		shot.Shows = fmt.Sprintf("It shows only the part of the page that is visible now: %.0f by %.0f from %.0f, %.0f of %.0f by %.0f pixels, and areas that scroll only as far as they are visible. For another part, give a ref in it.",
			seen.ClientWidth, seen.ClientHeight, seen.PageX, seen.PageY, whole.Width, whole.Height)
	}
	if clip.Scale < 1 {
		shot.Shows += " It is scaled down."
	}
	return shot, nil
}

func (a *action) capture(ctx context.Context, t sight, clip page.Viewport) (*Picture, error) {
	answer, err := call(ctx, a.e.conn, t.session, page.CaptureScreenshot, page.CaptureScreenshotParams{
		Format: page.CaptureScreenshotFormatPng, Clip: &clip,
	})
	if err != nil {
		return nil, err
	}
	size, err := png.DecodeConfig(bytes.NewReader(answer.Data))
	if err != nil {
		return nil, err
	}
	return &Picture{PNG: answer.Data, Width: size.Width, Height: size.Height}, nil
}

// shrink returns by how much a picture has to be scaled to be small enough, or 1.
func shrink(shot *Picture) float64 {
	scale := min(1, picture.MaxSide/float64(max(shot.Width, shot.Height, 1)))
	if len(shot.PNG) > picture.MaxBytes {
		scale = min(scale, picture.Shrink(len(shot.PNG)))
	}
	return scale
}

func (a *action) noPicture() error {
	switch {
	case a.ctx.Err() != nil:
		return context.Cause(a.ctx)
	case a.e.over():
		return errEnded
	}
	return errNoPicture
}

// hides reports whether a part of the page, or of a frame in it, can only be seen after
// scrolling.
func (a *action) hides(ctx context.Context, t sight) bool {
	var asked []pending[runtime.EvaluateResult]
	for _, p := range a.e.places(t.id) {
		asked = append(asked, send(a.e.conn, p.session, runtime.Evaluate, runtime.EvaluateParams{
			Expression: "muxon.hides()", ContextID: p.id, ReturnByValue: yes(),
		}))
	}
	ctx, cancel := context.WithTimeout(ctx, answerLimit)
	defer cancel()
	hides := false
	for _, p := range asked {
		var more bool
		answer, err := p.wait(ctx)
		if err == nil && answer.Result != nil && unmarshal(answer.Result.Value, &more) == nil {
			hides = hides || more
		}
	}
	return hides
}
