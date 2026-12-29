package ui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

// loadAbove is how close to the first loaded message, in pixels, the user scrolls
// before earlier ones are loaded.
const loadAbove = 400

// The views of a session.
const (
	chatTab    = "chat"
	changesTab = "changes"
)

// chatView shows a session and sends goals to it.
type chatView struct {
	w       *Window
	session *app.Session
	stop    func()
	// ctx ends when the session is closed.
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup

	chat   *state.Chat
	loaded *state.Window
	feed   *state.Feed
	shown  []shownRow
	// views are the texts of the loaded replies, by widget ID.
	views map[string]*fluidui.MarkdownView

	scroller *fluidui.MessageScroller
	tasks    *fluidui.TaskList
	planned  *fluidui.Property[bool]
	prompt   *fluidui.PromptInput
	changes  *changesView
	status   *statusLine
	// inChat and inChanges say which view is shown.
	inChat, inChanges *fluidui.Property[bool]
	// auto is whether commands run without asking.
	auto *fluidui.Property[bool]
	// archived is whether the session is archived.
	archived *fluidui.Property[bool]
	// connecting is the provider that is being connected, or empty.
	connecting string
	// loading is set while earlier messages are about to be added.
	loading bool
}

// newChatView follows session. The caller adds [chatView.element] to the window.
func newChatView(w *Window, session *app.Session) *chatView {
	c := &chatView{w: w, session: session, views: map[string]*fluidui.MarkdownView{}}
	c.feed = state.NewFeed(func() { c.post(c.draw) })
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.changes, c.status = newChangesView(c), newStatusLine(c)
	c.inChat, c.inChanges = fluidui.NewProperty(true), fluidui.NewProperty(false)
	var past app.Snapshot
	past, c.stop = session.Subscribe(c.feed.Add)
	c.chat = state.NewChat(past)
	c.loaded = state.NewWindow(c.chat)
	c.planned = fluidui.NewProperty(len(c.chat.Tasks()) > 0)
	c.auto = fluidui.NewProperty(session.Auto())
	c.archived = fluidui.NewProperty(false)
	return c
}

func (c *chatView) element() fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.FlexRow(
			fluidui.NewTabs(fluidui.TabsProps{
				Items: []fluidui.TabItem{{Value: chatTab, Text: "Chat"}, {Value: changesTab, Text: "Changes"}},
				Value: chatTab, OnChange: c.turnTo,
			}).ID("tabs").Width(fluidui.Px(220)).Height(fluidui.Px(32)).NoShrink(),
			c.status.element(),
		).ID("header").Fluid().NoShrink().Gap(12).Align(fluidui.AlignCenter).Padding(12, 16, 8, 16),
		c.archivedNote().BindVisible(c.archived),
		c.conversation().BindVisible(c.inChat),
		c.changes.element().BindVisible(c.inChanges),
	).ID("session").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0))
}

// archivedNote says that the session is archived, and what brings it back.
func (c *chatView) archivedNote() fluidui.Element {
	on := target{folder: c.session.Workspace(), session: c.session.ID()}
	return fluidui.FlexRow(
		fluidui.Text("This session is archived. It goes back to the list when you send a goal.").FontSize(13).Grow(1).Basis(fluidui.Px(0)),
		fluidui.Button("Restore").Icon("archive-restore").ID("restore").AccessibleName("Restore this session").Variant(fluidui.Outline).Small().NoShrink().
			OnClick(func() { c.w.restore(on) }),
	).ID("archived").NoShrink().Gap(12).Align(fluidui.AlignCenter).Padding(8, 16, 8, 16).
		Background(fluidui.Paint{Theme: fluidui.ColorMuted})
}

// turnTo shows the chat or the changes.
func (c *chatView) turnTo(tab string) {
	c.inChat.Set(tab == chatTab)
	c.inChanges.Set(tab == changesTab)
	if tab == changesTab {
		c.changes.refresh()
		return
	}
	c.w.report("Focus", c.prompt.Focus())
}

// showRequest goes to the question or command that waits for the user.
func (c *chatView) showRequest() {
	row := c.chat.Open()
	if row == nil {
		return
	}
	c.w.report("Show the chat", c.w.ui.SetTabsValue("tabs", chatTab))
	c.w.report("Show the question", c.scroller.ScrollToMessage(row.ID))
}

// background runs work that [chatView.close] waits for. It must end when c.ctx does.
func (c *chatView) background(work func()) {
	c.work.Go(work)
}

// post runs do on the UI thread, unless another session is shown by then.
func (c *chatView) post(do func()) {
	c.w.ui.Post(func() {
		if c.w.chat == c {
			do()
		}
	})
}

func (c *chatView) conversation() fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.FlexColumn(c.messages()).ID("messages-holder").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)),
		fluidui.FlexColumn(
			fluidui.NewTaskList(fluidui.TaskListProps{Tasks: c.plan(), Active: c.chat.Status().Running}).ID("tasks").Into(&c.tasks).BindVisible(c.planned),
			fluidui.NewPromptInput(fluidui.PromptInputProps{
				Placeholder: "Ask muxon to change something",
				Busy:        c.chat.Status().Running,
				OnSubmit:    c.send,
				OnStop:      c.session.Cancel,
				Footer:      []fluidui.Element{c.autoSwitch()},
			}).ID("prompt").Into(&c.prompt),
		).Fluid().MaxWidth(fluidui.Px(860)).AlignSelf(fluidui.AlignCenter).NoShrink().Gap(8).Padding(8, 24, 20, 24),
	).ID("chat").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0))
}

func (c *chatView) messages() fluidui.Element {
	c.shown = nil
	clear(c.views)
	return fluidui.NewMessageScroller(fluidui.MessageScrollerOptions{
		Flex: &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)},
		Gap:  14, Padding: fluidui.Edges{Top: 20, Right: 24, Bottom: 12, Left: 24},
		Follow: true, MaxWidth: 860, Messages: c.elements(c.loaded.Rows(), true), OnChange: c.scrolled,
	}).ID("messages").Into(&c.scroller)
}

// elements makes the elements of rows that are not shown yet, and records them after
// the rows that are shown, or before them.
func (c *chatView) elements(rows []*state.Row, after bool) []fluidui.Element {
	var (
		elements []fluidui.Element
		added    []shownRow
	)
	for _, row := range rows {
		element, update := c.newRow(row)
		elements = append(elements, element)
		added = append(added, shownRow{id: row.ID, rev: row.Rev, update: update})
	}
	if after {
		c.shown = append(c.shown, added...)
	} else {
		c.shown = append(added, c.shown...)
	}
	return elements
}

// draw shows the events that arrived since the last call.
func (c *chatView) draw() {
	for _, ev := range c.feed.Take() {
		c.chat.Apply(ev)
		c.w.projects.follow(ev)
		if _, finished := ev.(app.GoalFinished); finished {
			c.changes.refresh()
		}
	}
	c.sync()
}

// sync makes the screen match the chat.
func (c *chatView) sync() {
	c.status.draw()
	running := c.chat.Status().Running
	c.prompt.SetBusy(running)
	c.tasks.SetActive(running)
	c.w.report("Show the tasks", c.tasks.SetTasks(c.plan()))
	c.planned.Set(len(c.chat.Tasks()) > 0)
	c.auto.Set(c.session.Auto())
	if c.scroller.State().AtLatest && c.loaded.Trim() {
		c.rebuild()
		return
	}
	rows := c.loaded.Rows()
	position := map[string]int{}
	for i, row := range rows {
		position[row.ID] = i
	}
	c.shown = slices.DeleteFunc(c.shown, func(shown shownRow) bool {
		_, still := position[shown.id]
		if !still {
			delete(c.views, shown.id+"-text")
			c.w.report("Remove a message", c.w.ui.RemoveTree(shown.id))
		}
		return !still
	})
	for i, row := range rows[:len(c.shown)] {
		if shown := &c.shown[i]; shown.rev != row.Rev {
			shown.rev = row.Rev
			shown.update(row)
		}
	}
	if more := rows[len(c.shown):]; len(more) > 0 {
		c.w.report("Show a message", c.scroller.Append(c.elements(more, true)...))
	}
	forgetRemoved(c.w.ui)
}

// plan is the model's task list. The first task that is not done is the one at work.
func (c *chatView) plan() []fluidui.Task {
	var plan []fluidui.Task
	next := fluidui.TaskRunning
	for _, task := range c.chat.Tasks() {
		status := fluidui.TaskCompleted
		if !task.Done {
			status, next = next, fluidui.TaskPending
		}
		plan = append(plan, fluidui.Task{Title: task.Text, Status: status})
	}
	return plan
}

// rebuild makes a new list, because removing many messages one by one is slow.
func (c *chatView) rebuild() {
	c.w.report("Unload messages", c.w.ui.RemoveTree("messages"))
	c.w.report("Show messages", c.w.ui.AddChildTree("messages-holder", c.messages()))
	forgetRemoved(c.w.ui)
}

// scrolled loads earlier messages when the user comes near the first one.
func (c *chatView) scrolled(at fluidui.MessageScrollerState) {
	if c.loading || at.Following || at.Offset.Y > loadAbove || c.loaded.Hidden() == 0 {
		return
	}
	c.loading = true
	c.post(func() {
		c.loading = false
		c.w.report("Load earlier messages", c.scroller.Prepend(c.elements(c.loaded.Earlier(), false)...))
	})
}

func (c *chatView) send(text string) {
	err := c.session.Send(text)
	if err == nil {
		c.scroller.JumpToLatest()
		return
	}
	c.prompt.SetValue(text)
	if errors.Is(err, app.ErrUntrusted) {
		c.w.askTrust(c.session, func() {
			c.prompt.SetValue("")
			c.send(text)
		})
		return
	}
	c.w.report("Send", err)
}

// note adds a line of the app itself to the chat.
func (c *chatView) note(text string, failed bool) {
	c.chat.Note(text, failed)
	c.sync()
}

// copySelection copies a selection that includes a table. FluidUI moves the focus to
// the table, where its own shortcut does nothing.
func (c *chatView) copySelection() bool {
	id, _, inTable := strings.Cut(c.w.ui.Focused(), "::table:")
	view := c.views[id]
	if !inTable || view == nil {
		return false
	}
	c.w.report("Copy", view.CopySelection())
	return true
}

func (c *chatView) close() {
	c.cancel()
	c.stop()
	c.session.Close()
	c.work.Wait()
}
