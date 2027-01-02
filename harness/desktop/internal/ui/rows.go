package ui

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// shownRow is a row of the chat that is on the screen.
type shownRow struct {
	id  string
	rev int
	// content is what the row shows. It is hidden while the row sleeps.
	content *fluidui.Widget
	// update draws a later version of the row.
	update func(*state.Row)
}

// newRow returns the element that shows row, and how to update it.
func (c *chatView) newRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	switch {
	case row.Kind == state.Goal:
		return c.goalRow(row)
	case row.Kind == state.Reply:
		return c.replyRow(row)
	case row.Kind == state.Tools:
		return c.toolsRow(row)
	case row.Approval != nil:
		return c.approvalRow(row)
	case row.Question != nil:
		return c.questionRow(row)
	case row.Kind == state.Check:
		return c.checkRow(row)
	case row.Kind == state.Page:
		return c.pageRow(row)
	default:
		return c.noteRow(row)
	}
}

func (c *chatView) goalRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	text, shown := row.Text, len(row.Pictures)
	when := fluidui.NewProperty(app.Ago(row.At, time.Now()))
	return fluidui.FlexColumn(
			fluidui.NewBubble(text, fluidui.BubbleProps{End: true, Variant: fluidui.BubbleSecondary}).ID(row.ID+"-text"),
			fluidui.FlexRow(c.goalPictures(row.ID, row.Pictures)...).ID(row.ID+"-pictures").Wrap().Gap(6),
			fluidui.FlexRow(
				iconButton(row.ID+"-copy", "Copy your message", "copy", func() { c.w.copy(text) }),
				fluidui.Text("").BindText(when).ID(row.ID+"-when").FontSize(12).Muted().NoShrink(),
			).Gap(6).Align(fluidui.AlignCenter),
		).ID(row.ID).AccessibleName("You: " + text).Align(fluidui.AlignEnd).Gap(2), func(row *state.Row) {
			when.Set(app.Ago(row.At, time.Now()))
			for _, button := range c.goalPictures(row.ID, row.Pictures)[shown:] {
				c.w.report("Show a picture", c.w.ui.AddChildTree(row.ID+"-pictures", button))
			}
			shown = len(row.Pictures)
		}
}

func (c *chatView) replyRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	var (
		thinking *fluidui.Reasoning
		view     *fluidui.MarkdownView
		text     = row.Text
		thinks   = fluidui.NewProperty(row.Thinking != "")
		finished = fluidui.NewProperty(!row.Live)
	)
	when := fluidui.NewProperty(app.Ago(row.At, time.Now()))
	thinkingID := row.ID + "-thinking"
	actions := []fluidui.Element{iconButton(row.ID+"-copy", "Copy the reply", "copy", func() { c.w.copy(text) })}
	if row.ID == c.undo.at {
		actions = append(actions, c.undo.element())
	}
	element := fluidui.FlexColumn(
		fluidui.NewReasoning(fluidui.ReasoningProps{
			Text: row.Thinking, Active: true, Open: c.opened[thinkingID], OnOpenChange: c.remember(thinkingID),
		}).ID(thinkingID).Into(&thinking).BindVisible(thinks),
		fluidui.NewMarkdownView(fluidui.MarkdownViewOptions{
			Text: text, AutoHeight: true, Padding: &fluidui.Edges{}, OnLink: c.w.openLink,
			Images: fluidui.MarkdownImageOptions{BaseDir: c.session.Workspace()},
		}).ID(row.ID+"-text").Into(&view),
		fluidui.FlexRow(
			fluidui.FlexRow(actions...).ID(actionsID(row.ID)).Gap(2).Align(fluidui.AlignCenter).NoShrink(),
			fluidui.Text("").BindText(when).ID(row.ID+"-when").FontSize(12).Muted().NoShrink(),
		).Gap(6).Align(fluidui.AlignCenter).BindVisible(finished),
	).ID(row.ID).Gap(4)
	c.views[row.ID+"-text"] = view
	return element, func(row *state.Row) {
		if row.Thinking != "" {
			thinking.SetText(row.Thinking)
		}
		thinks.Set(row.Thinking != "")
		finished.Set(!row.Live)
		when.Set(app.Ago(row.At, time.Now()))
		if row.Text != text {
			text = row.Text
			c.w.report("Show the reply", view.SetText(text))
		}
	}
}

func (c *chatView) toolsRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	var group *fluidui.WorkGroup
	shown := map[string]*callRow{}
	entry := func(call app.ToolCall) fluidui.Element {
		view, element := c.newCall(call)
		shown[call.ID] = view
		return element
	}
	var entries []fluidui.Element
	for _, call := range row.Calls {
		entries = append(entries, entry(call))
	}
	props := groupProps(row.Calls)
	props.Open, props.OnOpenChange = c.opened[row.ID], c.remember(row.ID)
	element := fluidui.NewWorkGroup(props, entries...).ID(row.ID).Into(&group)
	return element, func(row *state.Row) {
		for _, call := range row.Calls {
			view := shown[call.ID]
			if view == nil {
				c.w.report("Show a tool", group.Append(entry(call)))
				continue
			}
			view.update(call)
		}
		props := groupProps(row.Calls)
		group.SetSummary(props.Summary)
		group.SetActive(props.Active)
		group.SetFailed(props.Failed)
	}
}

// callRow shows a tool call, with a button for the picture that it took.
type callRow struct {
	view    *fluidui.ToolCall
	picture provider.Image
	// name is that of the picture.
	name       *fluidui.Property[string]
	hasPicture *fluidui.Property[bool]
}

func (c *chatView) newCall(call app.ToolCall) (*callRow, fluidui.Element) {
	row := &callRow{name: fluidui.NewProperty(""), hasPicture: fluidui.NewProperty(false)}
	row.show(call.Images)
	id := "call-" + call.ID
	props := callProps(call)
	props.Open, props.OnOpenChange = c.opened[id], c.remember(id)
	return row, fluidui.FlexColumn(
		fluidui.NewToolCall(props).ID(id).Into(&row.view),
		openRow(
			fluidui.Button("Open the picture").Icon("image").ID(id+"-picture").OnClick(func() { c.openPicture(row.picture) }),
			fluidui.Text("").BindText(row.name),
		).BindVisible(row.hasPicture),
	).ID(id + "-row").Fluid()
}

func (r *callRow) show(pictures []provider.Image) {
	if len(pictures) > 0 {
		r.picture = pictures[len(pictures)-1]
		r.name.Set(app.PictureName(r.picture))
	}
	r.hasPicture.Set(len(pictures) > 0)
}

func (r *callRow) update(call app.ToolCall) {
	r.view.SetSummary(call.Summary)
	r.view.SetOutput(call.Text)
	r.view.SetStatus(callStatus(call))
	r.show(call.Images)
}

func (c *chatView) openPicture(picture provider.Image) {
	go func() { c.w.report("Open the picture", c.session.OpenPicture(picture)) }()
}

func groupProps(calls []app.ToolCall) fluidui.WorkGroupProps {
	title, summary := calls[0].Title, ""
	if len(calls) > 1 {
		title, summary = app.DescribeGroup(calls)
	}
	last := calls[len(calls)-1]
	return fluidui.WorkGroupProps{Summary: strings.TrimSpace(title + "  " + summary), Active: !last.Done, Failed: last.Done && !last.OK}
}

func callStatus(call app.ToolCall) fluidui.ToolCallStatus {
	switch {
	case !call.Done:
		return fluidui.ToolCallRunning
	case call.OK:
		return fluidui.ToolCallSucceeded
	default:
		return fluidui.ToolCallFailed
	}
}

// callProps is what a row says about a tool call.
func callProps(call app.ToolCall) fluidui.ToolCallProps {
	return fluidui.ToolCallProps{
		Name: call.Title, Summary: call.Summary, Status: callStatus(call),
		Input: argumentsText(call.Input), Output: call.Text, Quiet: true,
	}
}

// argumentsText writes the arguments of any tool for a person: one per line, and
// text of several lines as it is.
func argumentsText(args json.RawMessage) string {
	dec := json.NewDecoder(strings.NewReader(string(args)))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return string(args)
	}
	var lines []string
	for dec.More() {
		name, err := dec.Token()
		var value json.RawMessage
		if err != nil || dec.Decode(&value) != nil {
			return string(args)
		}
		var text string
		if json.Unmarshal(value, &text) != nil {
			text = string(value)
		}
		separator := " "
		if strings.Contains(text, "\n") {
			separator = "\n"
		}
		lines = append(lines, fmt.Sprintf("%v:%s%s", name, separator, text))
	}
	return strings.Join(lines, "\n")
}

// checkRow shows a check of the work, also while it runs. Its output opens on a click.
func (c *chatView) checkRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	var view *fluidui.ToolCall
	return fluidui.NewToolCall(fluidui.ToolCallProps{
			Name: "Checks", Summary: checkText(row, time.Now()), Status: checkStatus(row), Output: row.Output, Quiet: true,
			Open: c.opened[row.ID], OnOpenChange: c.remember(row.ID),
		}).ID(row.ID).Into(&view), func(row *state.Row) {
			view.SetSummary(checkText(row, time.Now()))
			view.SetOutput(row.Output)
			view.SetStatus(checkStatus(row))
		}
}

// checkText says how a check went, or how long it has been running.
func checkText(row *state.Row, now time.Time) string {
	if !row.Live {
		return row.Text
	}
	return fmt.Sprintf("running for %s · %s", max(0, now.Sub(row.Started)).Truncate(time.Second), row.Text)
}

func checkStatus(row *state.Row) fluidui.ToolCallStatus {
	switch {
	case row.Live:
		return fluidui.ToolCallRunning
	case row.Tone == state.Good:
		return fluidui.ToolCallSucceeded
	default:
		return fluidui.ToolCallFailed
	}
}

// pageRow is the line of a page that the model showed. Its button shows the page again.
func (c *chatView) pageRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	file := row.Text
	return openRow(
		fluidui.Button("Show the page").Icon("app-window").ID(row.ID+"-show").AccessibleName("Show the page "+file).WithTooltip(file).
			OnClick(func() { c.openPage(file) }),
		fluidui.Text(file),
	).ID(row.ID), func(*state.Row) {}
}

// openRow is a line with a button that shows a file to the user, and what the file is called.
func openRow(button, name fluidui.Element) fluidui.Element {
	return fluidui.FlexRow(
		button.Variant(fluidui.Outline).Small().NoShrink(),
		name.FontSize(13).Muted().Truncate().Grow(1).Basis(fluidui.Px(0)),
	).Gap(10).Align(fluidui.AlignCenter)
}

func (c *chatView) openPage(file string) {
	c.background(func() {
		page, err := c.session.OpenPreview(file)
		c.post(func() {
			if err != nil {
				c.w.report("Show the page", err)
				return
			}
			c.w.showPage(page, true)
		})
	})
}

func (c *chatView) noteRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	text := fluidui.NewProperty(row.Text)
	return fluidui.Text("").BindText(text).ID(row.ID).FontSize(13).Fluid().Tone(tones[row.Tone]), func(row *state.Row) { text.Set(row.Text) }
}

// webLink returns the address if the app may open it, or "". Links come from the
// model, and other schemes can start programs.
func webLink(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		if u.Host != "" {
			return u.String()
		}
	case "mailto":
		return u.String()
	}
	return ""
}
