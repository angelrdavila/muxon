// Package state turns the events of a session into what the screen shows. It knows
// nothing about windows, so its tests don't need one.
package state

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// Kind says what a [Row] shows.
type Kind string

// The kinds of rows.
const (
	Goal    Kind = "goal"
	Reply   Kind = "reply"
	Tools   Kind = "tools"
	Check   Kind = "check"
	Page    Kind = "page"
	Request Kind = "request"
	Note    Kind = "note"
	End     Kind = "end"
)

// Row is one entry of the conversation.
type Row struct {
	// ID stays the same while the row changes. It is unique in the chat.
	ID   string
	Kind Kind
	// Rev goes up with every change of the row.
	Rev int

	// Text is the goal, reply, check, note or result, or the file of a page, relative to
	// the workspace. Of a check that runs it is the command.
	Text string
	// Thinking is the reasoning of a reply that is not finished.
	Thinking string
	// Live is set while the model writes the reply, or while the check runs.
	Live bool
	// Started is when a check that runs began.
	Started time.Time
	// At is when the row appeared, so the interface can say how long ago it was.
	At time.Time
	// Tone is how good a check, note or end is.
	Tone Tone
	// Output is what a check printed.
	Output string
	// Pictures are what the user gave to a goal.
	Pictures []provider.Image
	// Calls are tool calls that are shown as one.
	Calls []app.ToolCall

	// Question or Approval is set for a request.
	Question *app.QuestionAsked
	Approval *app.Approval
	// Open is set while the goal waits for the answer.
	Open bool
	// Answer is what the user replied, if this screen sent the reply or auto mode gave it.
	Answer string
}

// Task is a step of the plan that the model keeps for a goal.
type Task struct {
	Text string
	Done bool
}

// Chat is the conversation of one session, and what it is doing now. It is not safe
// for concurrent use.
type Chat struct {
	rows     []*Row
	calls    map[string]*Row
	requests map[string]*Row
	revs     int

	// reply is the unfinished reply. It is always the last row.
	reply  *Row
	pieces provider.Delta
	// ended is set when the reply is complete and its final text may follow.
	ended bool

	// check is the check that runs, or nil.
	check *Row

	tasks  []Task
	status Status
	// pages are the files that the present goal showed.
	pages map[string]bool
}

// NewChat shows what happened in a session before the screen joined it.
func NewChat(past app.Snapshot) *Chat {
	c := &Chat{calls: map[string]*Row{}, requests: map[string]*Row{}, pages: map[string]bool{}}
	for _, ev := range past.Events {
		c.Apply(ev)
	}
	if past.Reply != (provider.Delta{}) {
		c.Apply(app.AssistantDelta{Delta: past.Reply})
	}
	if c.status.Running && !past.Running {
		// A resumed conversation has no end of its last goal.
		c.status.Running, c.status.State = false, ""
	}
	return c
}

// Rows returns the conversation, oldest first. The caller must not change it.
func (c *Chat) Rows() []*Row { return c.rows }

// Tasks returns the plan of the last goal.
func (c *Chat) Tasks() []Task { return c.tasks }

// Status returns what the session is doing.
func (c *Chat) Status() Status {
	status := c.status
	status.Waiting = status.Running && c.Open() != nil
	return status
}

// Open returns the request that waits for the user, or nil.
func (c *Chat) Open() *Row {
	for _, row := range slices.Backward(c.rows) {
		if row.Open {
			return row
		}
	}
	return nil
}

// Apply shows the next event.
func (c *Chat) Apply(ev app.Event) {
	if d, ok := ev.(app.AssistantDelta); ok {
		c.write(d.Delta)
		return
	}
	if text, ok := ev.(app.AssistantText); ok && c.reply != nil {
		c.reply.Text, c.reply.Thinking, c.reply.Live = text.Text, "", false
		c.touch(c.reply)
		c.reply, c.pieces = nil, provider.Delta{}
		return
	}
	if paused, ok := ev.(app.AutoPaused); ok {
		c.Note(paused.Describe(), false)
		return
	}
	c.dropReply()
	switch ev := ev.(type) {
	case app.GoalStarted:
		c.tasks = nil
		clear(c.pages)
		c.status.start(ev)
		c.add(Row{Kind: Goal, Text: ev.Text})
	case app.GoalPictures:
		c.addPictures(ev)
	case app.AssistantText:
		c.add(Row{Kind: Reply, Text: ev.Text})
	case app.ToolActivity:
		c.applyTool(ev.ToolActivity)
	case app.EngineEvent:
		c.status.apply(ev.Event)
		if text, failed := describe(ev.Event); text != "" {
			c.Note(text, failed)
		}
	case app.ContextRestored:
		c.status.Usage.ShowContext(ev.Event)
	case app.CheckStarted:
		c.endCheck()
		c.check = c.add(Row{Kind: Check, Text: tools.FormatCommand(ev.Command), Live: true, Started: ev.At})
	case app.CheckFinished:
		tone := Good
		if !ev.Passed {
			tone = Bad
		}
		c.showCheck(describeCheck(ev.Result), checkOutput(ev.Result), tone)
	case app.WorktreeOpened:
		c.Note(ev.Worktree.Describe(), len(ev.Worktree.Problems) > 0)
	case app.CommandWaits:
		c.Note(ev.Describe(), false)
	case app.WorktreeSetup:
		c.Note(strings.TrimSpace(ev.Describe()+"\n"+failedOutput(ev)), ev.Error != "")
	case app.PreviewOpened:
		if !c.pages[ev.Path] {
			c.pages[ev.Path] = true
			c.add(Row{Kind: Page, Text: ev.Path})
		}
	case app.QuestionAsked:
		c.requests[ev.ID] = c.add(Row{ID: "request-" + ev.ID, Kind: Request, Question: &ev, Open: true})
	case app.CommandAsked:
		c.askApproval(ev.Describe())
	case app.SiteAsked:
		c.askApproval(ev.Describe())
	case app.RequestClosed:
		if row := c.requests[ev.ID]; row != nil && row.Open {
			row.Open = false
			row.Answer = cmp.Or(row.Answer, ev.Answer)
			c.touch(row)
		}
	case app.GoalFinished:
		c.finish(ev)
	}
}

// Checking reports whether a check runs.
func (c *Chat) Checking() bool { return c.check != nil }

// showCheck shows how a check went, in the row of the one that runs.
func (c *Chat) showCheck(text, output string, tone Tone) {
	row := c.check
	if row == nil {
		row = c.add(Row{Kind: Check})
	}
	row.Text, row.Output, row.Tone, row.Live = text, output, tone, false
	c.touch(row)
	c.check = nil
}

// endCheck marks a check that runs as one without a result.
func (c *Chat) endCheck() {
	if c.check != nil {
		c.showCheck("did not finish · "+c.check.Text, "", Plain)
	}
}

// failedOutput is what a setup command wrote, if that says why it failed.
func failedOutput(ev app.WorktreeSetup) string {
	if ev.Error == "" {
		return ""
	}
	return ev.Output
}

// addPictures shows the pictures of the goal that has just started.
func (c *Chat) addPictures(ev app.GoalPictures) {
	if last := c.last(); last != nil && last.Kind == Goal && len(ev.Images) > 0 {
		last.Pictures = ev.Images
		c.touch(last)
	}
	for _, problem := range ev.Problems {
		c.Note("Picture left out: "+problem, true)
	}
}

func (c *Chat) askApproval(req app.Approval) {
	c.requests[req.ID] = c.add(Row{ID: "request-" + req.ID, Kind: Request, Approval: &req, Open: true})
}

// Note adds a line from muxon itself, above a reply that is not finished.
func (c *Chat) Note(text string, failed bool) {
	pieces, ended := c.pieces, c.ended
	c.dropReply()
	tone := Plain
	if failed {
		tone = Bad
	}
	c.add(Row{Kind: Note, Text: text, Tone: tone})
	if pieces != (provider.Delta{}) {
		c.write(pieces)
		c.ended = ended
	}
}

// Undone records that files changed after the last goal, so that its result no longer
// describes them.
func (c *Chat) Undone() {
	if !c.status.Running {
		c.status.State, c.status.Reason = "", ""
	}
}

// Answered records what the user replied to a request.
func (c *Chat) Answered(requestID, answer string) {
	if row := c.requests[requestID]; row != nil {
		row.Answer = answer
		c.touch(row)
	}
}

func (c *Chat) write(piece provider.Delta) {
	if piece.Reset {
		c.ended = true
		return
	}
	if c.ended {
		c.dropReply()
	}
	c.pieces = app.Join(c.pieces, piece)
	if c.reply == nil {
		c.reply = c.add(Row{Kind: Reply, Live: true})
	}
	c.reply.Text, c.reply.Thinking = c.pieces.Text, c.pieces.Reasoning
	c.status.Doing = app.DescribeReply(c.pieces)
	c.touch(c.reply)
}

// dropReply removes an unfinished reply, because it was not meant to be read.
func (c *Chat) dropReply() {
	if c.reply != nil {
		c.rows = c.rows[:len(c.rows)-1]
	}
	c.reply, c.pieces, c.ended = nil, provider.Delta{}, false
	c.status.Doing = ""
}

func (c *Chat) applyTool(act director.ToolActivity) {
	call, ok := app.DescribeTool(act)
	if !ok {
		return
	}
	if act.Done && act.OK {
		c.tasks = follow(c.tasks, act)
	}
	row := c.calls[act.ID]
	if row == nil {
		if last := c.last(); last != nil && last.Kind == Tools && app.SameGroup(last.Calls[0], call) {
			row = last
			row.Calls = append(slices.Clip(row.Calls), call)
			c.touch(row)
		} else {
			row = c.add(Row{ID: "tools-" + act.ID, Kind: Tools, Calls: []app.ToolCall{call}})
		}
		c.calls[act.ID] = row
		return
	}
	row.Calls = slices.Clone(row.Calls)
	i := slices.IndexFunc(row.Calls, func(other app.ToolCall) bool { return other.ID == act.ID })
	row.Calls[i] = call
	c.touch(row)
}

func (c *Chat) finish(ev app.GoalFinished) {
	c.status.finish(ev.Outcome)
	c.endCheck()
	for _, row := range c.requests {
		if row.Open {
			row.Open = false
			c.touch(row)
		}
	}
	text, tone := ending(ev.Outcome)
	if caveat := ev.Outcome.Caveat(); caveat != "" {
		text += ": " + caveat
	}
	if ev.Error != "" {
		text = strings.TrimSpace(text + "\n" + ev.Error)
	}
	c.add(Row{Kind: End, Text: text, Tone: tone})
}

func (c *Chat) last() *Row {
	if len(c.rows) == 0 {
		return nil
	}
	return c.rows[len(c.rows)-1]
}

func (c *Chat) add(row Row) *Row {
	if row.At.IsZero() {
		row.At = time.Now()
	}
	if row.ID == "" {
		row.ID = string(row.Kind) + "-" + strconv.Itoa(len(c.rows))
	}
	c.touch(&row)
	c.rows = append(c.rows, &row)
	return &row
}

func (c *Chat) touch(row *Row) {
	c.revs++
	row.Rev = c.revs
}

// Words turns a code of the engine, such as "user_cancel", into words.
func Words(code string) string {
	text := strings.TrimSpace(strings.ReplaceAll(code, "_", " "))
	if text == "" {
		return ""
	}
	first, size := utf8.DecodeRuneInString(text)
	return string(unicode.ToUpper(first)) + text[size:]
}
