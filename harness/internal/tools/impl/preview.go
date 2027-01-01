package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/tools/schema"
)

// lookLimit bounds looking at a page, with the start of the browser.
const lookLimit = 45 * time.Second

// windows are the sizes in which a page is looked at: a common one of a computer, and the
// narrow one of a phone.
var windows = []struct{ width, height int }{{1280, 800}, {360, 800}}

type previewTool struct {
	options func() (browser.Options, error)
}

// NewPreview returns the tool that shows a file to the user, and tells the model what an HTML
// page looks like. options says which browser muxon looks with.
func NewPreview(options func() (browser.Options, error)) tools.Tool {
	return &previewTool{options: options}
}

func (*previewTool) Name() string { return "preview" }

func (*previewTool) Spec() tools.Spec {
	return tools.Spec{
		Name: "preview",
		Description: "Show the user a file of the project, such as a mock-up or a document that you wrote. " +
			"It can be of any type. The project keeps it in its list of documents. " +
			"For an HTML file it also returns pictures of the page and what is wrong with its layout",
		Parameters: schema.FromStruct(previewArgs{}),
	}
}

type previewArgs struct {
	Path string `json:"path" jsonschema:"required"`
}

const (
	pageLimits = "The page gets nothing from the internet and has no storage. It can only use files from its own folder and below."

	shownText = `The user has this page now: %s
It loads again by itself when its files change.`

	notShownText = "No user is here to look at it. Name this file at the end, so that they can open it: %s"

	soundText = "No text is cut off, covered, too small or too pale, and nothing sticks out of its box. " +
		"That can't be told of text in a picture, in a canvas, on a gradient, below the end of the picture or in a part that opens later. Only the picture shows whether the page looks right."

	otherProgramText = "muxon can't show what is in a file of this type, so the user has to open it in another program."

	firstLookText = `This was look %d of %d at this mock-up. Now review it like someone who did not make it and has to say what is wrong. Write down its three worst faults. Look for these, in this order:
1. Broken: things that overlap, stick out, are cut off, or do not line up; columns, rows or gaps that should be equal and are not.
2. Untrue: dates, sums, counts and names that do not agree with each other.
3. Missing: what the user asked for, or what the app shows around every screen.
4. Weak: nothing stands out, or all is crowded, empty or plain.
Then fix them and call preview again.`

	nextLookText = `This was look %d of %d at this mock-up. Check in the pictures that the faults you named are gone and that no new one came. Fix what is left and call preview again. If nothing is left, end the goal.`

	lastLookText = `This was look %d of %d at this mock-up. Fix only what is broken. Then end the goal, and tell the user what is still weak.`
)

func (t *previewTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	_ = env.EnsureSecurity()
	var a previewArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "preview", "invalid preview args"), nil
	}
	server := preview.New(env.Workspace.Root(), env.Policy)
	defer func() {
		if err := server.Close(); err != nil {
			slog.Warn("could not end a preview", "err", err)
		}
	}()
	found, err := server.File(a.Path)
	if err != nil {
		return tools.Fail(env, "preview", err.Error()), nil
	}
	file := found.Name
	if env.KeepShown != nil {
		if err := env.KeepShown(ctx, file); err != nil {
			slog.Warn("a shown file is not in the list of documents", "err", err)
		}
	}
	text := fmt.Sprintf(notShownText, file)
	if env.ShowPreview != nil {
		address, err := env.ShowPreview(ctx, a.Path)
		if err != nil {
			env.NoteLook(file, tools.Look{Failed: true})
			return tools.Fail(env, "preview", err.Error()), nil
		}
		if err := env.AllowOwnPage(address); err != nil {
			slog.Warn("the user is asked about the site of a preview", "err", err)
		}
		text = fmt.Sprintf(shownText, address)
	}
	switch found.Kind {
	case preview.HTML:
		text += "\n" + pageLimits
	case preview.Other:
		return tools.OK(env, "preview", text+"\n"+otherProgramText, 0, 0), nil
	default:
		return tools.OK(env, "preview", text, 0, 0), nil
	}
	seen, err := t.look(ctx, env, server, file)
	if ctx.Err() != nil {
		return tools.Fail(env, "preview", context.Cause(ctx).Error()), nil
	}
	if err != nil {
		seen = sighting{text: "muxon could not look at the page, so nothing checked its layout: " + err.Error()}
	}
	parts := []string{text, seen.text}
	if n := env.NoteLook(file, tools.Look{Failed: err != nil, Flaws: seen.flaws, Files: server.Used(file)}); n > 0 && err == nil {
		parts = append(parts, reviewText(n))
	}
	res := tools.OK(env, "preview", strings.Join(parts, "\n\n"), 0, 0)
	res.Images = seen.pictures
	return res, nil
}

func reviewText(look int) string {
	text := nextLookText
	switch {
	case look == 1:
		text = firstLookText
	case look >= tools.MaxLooks:
		text = lastLookText
	}
	return fmt.Sprintf(text, look, max(look, tools.MaxLooks))
}

// sighting is what a page looks like.
type sighting struct {
	text     string
	flaws    int
	pictures []provider.Image
}

// look opens a page of server in a browser of its own, which reaches nothing but this
// computer and ends afterwards. So the page that the model has open stays as it is.
func (t *previewTool) look(ctx context.Context, env *tools.Env, server *preview.Server, file string) (seen sighting, err error) {
	ctx, cancel := context.WithTimeoutCause(ctx, lookLimit, fmt.Errorf("it took longer than %s", lookLimit))
	defer cancel()
	opt, err := t.options()
	if err != nil {
		return seen, fmt.Errorf("could not read how to start the browser: %w", err)
	}
	opt.Visible, opt.Offline, opt.ScrubKeys = false, true, env.ScrubKeys
	url, err := server.Open(file)
	if err != nil {
		return seen, err
	}
	address, err := security.ParseAddress(url)
	if err != nil {
		return seen, err
	}
	web := browser.New(opt)
	defer func() {
		if err := web.Close(); err != nil {
			slog.Warn("could not end the browser of a preview", "err", err)
		}
	}()
	own := func(_ context.Context, to security.Address) error {
		if to.Site() != address.Site() {
			return errors.New("a preview stays off the internet")
		}
		return nil
	}
	opened, err := web.Open(ctx, own, address)
	if err != nil {
		return seen, err
	}
	problems := opened.Problems
	var lines []string
	for _, window := range windows {
		view, err := web.Inspect(ctx, own, window.width, window.height)
		if err != nil {
			return seen, err
		}
		seen.flaws += len(view.Layout)
		problems = append(problems, view.Problems...)
		found, err := seen.add(env, view, window.width)
		if err != nil {
			return seen, err
		}
		lines = append(lines, found...)
	}
	if len(problems) > 0 {
		slices.Sort(problems)
		lines = append(lines, "Errors of the page:")
		// The server is gone when the model reads this, so only the paths help.
		short := strings.NewReplacer(url+"files/", "", url, "", address.Site(), "")
		for _, problem := range slices.Compact(problems) {
			lines = append(lines, "  "+short.Replace(problem))
		}
	}
	seen.text = strings.Join(lines, "\n")
	return seen, nil
}

// add takes in how a page looks in a window of a width.
func (s *sighting) add(env *tools.Env, view browser.View, width int) ([]string, error) {
	lines := []string{fmt.Sprintf("In a window %d pixels wide:", width)}
	if env.SavePicture != nil {
		path, err := env.SavePicture(view.Picture.PNG)
		if err != nil {
			return nil, fmt.Errorf("could not save the picture: %w", err)
		}
		s.pictures = append(s.pictures, provider.Image{Path: path, MediaType: "image/png", Width: view.Picture.Width, Height: view.Picture.Height})
		shows := "the whole page"
		if !view.Picture.Whole {
			shows = "the page from its start, but not all of it"
		}
		lines = append(lines, fmt.Sprintf("  Picture %d shows %s.", len(s.pictures), shows))
	}
	if view.Unfinished != "" {
		lines = append(lines, "  "+view.Unfinished)
	}
	if len(view.Layout) == 0 {
		return append(lines, "  "+soundText), nil
	}
	lines = append(lines, "  Layout problems:")
	for _, flaw := range view.Layout {
		lines = append(lines, "  - "+flaw)
	}
	return lines, nil
}
