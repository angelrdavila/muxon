package ui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	// loadNear is how close to the first or last loaded message, in pixels, the user scrolls
	// before more are loaded.
	loadNear = 400
	// keepNear is how far from what the user sees, in pixels, a message is before it is
	// unloaded. It is more than loadNear, so that the message is not loaded again at once.
	keepNear = 2 * loadNear
)

// chatView shows a session and sends goals to it.
type chatView struct {
	*liveSession
	// ctx ends when the user leaves the session.
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup

	loaded *state.Window
	shown  []shownRow
	// views are the texts of the loaded replies, by widget ID.
	views map[string]*fluidui.MarkdownView
	// opened and written have what the user opened in the messages and typed in them, by widget
	// ID, for when they load again.
	opened  map[string]bool
	written map[string]string

	scroller *fluidui.MessageScroller
	tasks    *fluidui.TaskList
	planned  *fluidui.Property[bool]
	prompt   *fluidui.PromptInput
	status   *statusLine
	picker   *modelPicker
	context  *contextMeter
	design   *designAction
	undo     *undoAction
	place    *placePicker
	// attachments go with the next goal.
	attachments *attachments
	// auto is whether commands run and sites open without asking.
	auto *fluidui.Property[bool]
	// autoState says next to the switch whether auto mode is on or paused.
	autoState *fluidui.Property[string]
	// archived is whether the session is archived.
	archived *fluidui.Property[bool]
	// empty is set while the session has no conversation yet, so the muxon title shows
	// in the middle of the chat.
	empty *fluidui.Property[bool]
	// timing is set while a tick is due that updates how long a check has been running.
	timing bool
	// loading is set while other messages are about to be loaded.
	loading bool
}

// newChatView shows l. The caller adds [chatView.element] to the window.
func newChatView(l *liveSession) *chatView {
	c := &chatView{liveSession: l, views: map[string]*fluidui.MarkdownView{}, opened: map[string]bool{}, written: map[string]string{}}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.status, c.picker, c.design = newStatusLine(c), newModelPicker(c), newDesignAction(c)
	c.attachments, c.place = newAttachments(c), newPlacePicker(c)
	c.context = newContextMeter()
	c.undo = &undoAction{c: c}
	c.loaded = state.NewWindow(c.chat)
	c.planned = fluidui.NewProperty(len(c.chat.Tasks()) > 0)
	c.auto = fluidui.NewProperty(l.session.Auto())
	c.autoState = fluidui.NewProperty(autoState(l.session))
	c.archived = fluidui.NewProperty(false)
	c.empty = fluidui.NewProperty(len(c.chat.Rows()) == 0)
	return c
}

// archivedNote says that the session is archived, and what brings it back.
func (c *chatView) archivedNote() fluidui.Element {
	on := c.target()
	return fluidui.FlexRow(
		fluidui.Text("This session is archived. It goes back to the list when you send a goal.").FontSize(13).Grow(1).Basis(fluidui.Px(0)),
		fluidui.Button("Restore").Icon("archive-restore").ID("restore").AccessibleName("Restore this session").Variant(fluidui.Outline).Small().NoShrink().
			OnClick(func() { c.w.restore(on) }),
	).ID("archived").NoShrink().Gap(12).Align(fluidui.AlignCenter).Padding(8, 16, 8, 16).
		Background(fluidui.Paint{Theme: fluidui.ColorMuted})
}

// showRequest goes to the question or command that waits for the user.
func (c *chatView) showRequest() {
	row := c.chat.Open()
	if row == nil {
		return
	}
	c.w.panel.uncover()
	if c.loaded.Reach(row) {
		c.rebuild()
	}
	c.w.report("Show the question", c.scroller.ScrollToMessage(holderID(row.ID)))
}

// background runs work that the window waits for before it closes. It must end when c.ctx does.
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

func (c *chatView) element() fluidui.Element {
	note := c.archivedNote().BindVisible(c.archived)
	if c.session.Incognito() {
		note = c.incognitoNote()
	}
	return fluidui.FlexColumn(
		note,
		fluidui.FlexColumn(
			c.welcome(),
			c.messages(),
		).ID("messages-holder").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0)),
		fluidui.FlexColumn(
			fluidui.NewTaskList(fluidui.TaskListProps{Tasks: c.plan(), Active: c.chat.Status().Running}).ID("tasks").Into(&c.tasks).BindVisible(c.planned),
			c.attachments.element(),
			fluidui.NewPromptInput(fluidui.PromptInputProps{
				Placeholder: c.invitation(),
				Busy:        c.chat.Status().Running,
				OnSubmit:    c.send,
				OnStop:      c.session.Cancel,
				Footer:      append([]fluidui.Element{c.attachments.button()}, c.w.dictation.elements(c)...),
			}).ID("prompt").Into(&c.prompt).BindEnabled(c.place.ready),
			c.controls(),
		).Fluid().MaxWidth(fluidui.Px(860)).AlignSelf(fluidui.AlignCenter).NoShrink().Gap(8).Padding(8, 24, 40, 24),
	).ID("session").Fluid().Grow(1).Basis(fluidui.Px(0)).MinHeight(fluidui.Px(0))
}

// welcome is the muxon title in the middle of a chat that has no conversation yet.
func (c *chatView) welcome() fluidui.Element {
	return fluidui.FlexColumn(
		fluidui.Text("muxon").ID("chat-empty-title").FontSize(28).Weight(700),
		fluidui.Text(c.describe()).ID("chat-empty-text").FontSize(13).Muted().TextAlign(fluidui.TextAlignCenter).MaxWidth(fluidui.Px(320)),
	).ID("chat-empty").Fluid().Grow(1).Center().Gap(8).BindVisible(c.empty)
}

// invitation is what the empty prompt box says.
func (c *chatView) invitation() string {
	if c.session.NoProject() {
		return "Ask muxon anything"
	}
	return "Ask muxon to change something"
}

// describe says what an empty chat is about.
func (c *chatView) describe() string {
	if c.session.Incognito() {
		return "muxon keeps nothing of this chat. Messages still go to the model provider, and changes outside of the folder of this chat stay."
	}
	if c.session.NoProject() {
		return "This chat has no project. Ask anything, or let muxon make something: its files go into a folder of this chat."
	}
	return "Ask muxon to change something in this project."
}

// controls are the settings and actions below the prompt. They take more lines where the
// chat is narrow, and the context stays at the right.
func (c *chatView) controls() fluidui.Element {
	return fluidui.FlexRow(
		fluidui.FlexRow(c.picker.element(), c.autoSwitch(), c.place.element()).ID("controls").
			Wrap().GapXY(8, 8).Align(fluidui.AlignCenter).Grow(1).Basis(fluidui.Px(0)).MinWidth(fluidui.Px(0)),
		c.context.element(),
	).Fluid().Gap(8).Align(fluidui.AlignStart)
}

func (c *chatView) messages() fluidui.Element {
	c.shown = nil
	clear(c.views)
	return fluidui.NewMessageScroller(fluidui.MessageScrollerOptions{
		Flex: &fluidui.FlexStyle{Width: fluidui.Percent(100), Grow: 1, Basis: fluidui.Px(0), MinHeight: fluidui.Px(0)},
		Gap:  14, Padding: fluidui.Edges{Top: 20, Right: 24, Bottom: 12, Left: 24},
		Follow: c.loaded.Newest(), MaxWidth: 860, Messages: c.elements(c.loaded.Rows(), true), OnChange: c.scrolled,
	}).ID("messages").Into(&c.scroller).BindVisible(fluidui.Computed(c.empty, func(empty bool) bool { return !empty }))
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
		elements = append(elements, hold(row.ID, element))
		added = append(added, shownRow{id: row.ID, rev: row.Rev, content: element.Widget, update: update})
	}
	if after {
		c.shown = append(c.shown, added...)
	} else {
		c.shown = append(added, c.shown...)
	}
	return elements
}

// sync makes the screen match the chat.
func (c *chatView) sync() {
	c.empty.Set(len(c.chat.Rows()) == 0)
	c.status.draw()
	c.time()
	running := c.chat.Status().Running
	c.prompt.SetBusy(running)
	c.design.draw(running)
	c.place.draw()
	c.tasks.SetActive(running)
	c.w.report("Show the tasks", c.tasks.SetTasks(c.plan()))
	c.planned.Set(len(c.chat.Tasks()) > 0)
	c.auto.Set(c.session.Auto())
	c.autoState.Set(autoState(c.session))
	at := c.scroller.State()
	switch {
	case at.AtLatest && len(c.loaded.Rows()) > len(c.shown)+c.loaded.Page():
		c.loaded.Trim()
	case at.AtLatest:
		c.unloadOldest()
	case below(at) > loadNear && c.loaded.Hold(len(c.shown)):
		c.scroller.SetFollow(false)
	}
	c.removeUnloaded()
	rows := c.loaded.Rows()
	for i, row := range rows[:len(c.shown)] {
		if shown := &c.shown[i]; shown.rev != row.Rev {
			shown.rev = row.Rev
			shown.update(row)
		}
	}
	if more := rows[len(c.shown):]; len(more) > 0 {
		c.w.report("Show a message", c.scroller.Append(c.elements(more, true)...))
	}
	c.undo.draw()
	forgetRemoved(c.w.ui)
}

// time updates each second how long a check has been running, until it ends.
func (c *chatView) time() {
	if c.timing || !c.chat.Checking() {
		return
	}
	c.timing = true
	time.AfterFunc(time.Second, func() {
		c.post(func() {
			c.timing = false
			rows := c.loaded.Rows()
			for i, row := range rows[:min(len(rows), len(c.shown))] {
				if row.Kind == state.Check && row.Live && c.shown[i].id == row.ID {
					c.shown[i].update(row)
				}
			}
			c.time()
		})
	})
}

// removeUnloaded takes messages off the screen that are not loaded or not in the chat any
// more. It uses Remove, because RemoveTree lays out the whole window for each message. The
// list keeps the place of the user.
func (c *chatView) removeUnloaded() {
	loaded := map[string]bool{}
	for _, row := range c.loaded.Rows() {
		loaded[row.ID] = true
	}
	c.shown = slices.DeleteFunc(c.shown, func(shown shownRow) bool {
		if loaded[shown.id] {
			return false
		}
		delete(c.views, shown.id+"-text")
		c.w.report("Remove a message", c.w.ui.Remove(holderID(shown.id)))
		return true
	})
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

// rebuild makes a new list for other messages.
func (c *chatView) rebuild() {
	c.w.report("Unload messages", c.w.ui.RemoveTree("messages"))
	c.w.report("Show messages", c.w.ui.AddChildTree("messages-holder", c.messages()))
	forgetRemoved(c.w.ui)
}

// below is how much of the loaded messages is under what the user sees, in pixels.
func below(at fluidui.MessageScrollerState) float64 {
	return at.ContentHeight - at.ViewportHeight - at.Offset.Y
}

// scrolled loads more messages when the user comes near the first or the last loaded one, and
// unloads those at the other end. It follows new messages again once the user is at the end.
func (c *chatView) scrolled(at fluidui.MessageScrollerState) {
	c.rest()
	if c.loading {
		return
	}
	switch before, after := c.loaded.Hidden(); {
	case after > 0 && below(at) <= loadNear:
		c.load(c.loadLater)
	case before > 0 && at.Offset.Y <= loadNear:
		c.load(c.loadEarlier)
	case after == 0 && at.AtLatest && !at.FollowEnabled:
		c.loading = true
		c.post(func() {
			c.scroller.SetFollow(true)
			c.loading = false
		})
	}
}

// load runs do, which loads other messages. It looks whether to load more only after the window
// laid out the new ones, because before that the user still seems to be near the end of the list.
func (c *chatView) load(do func()) {
	c.loading = true
	c.post(func() {
		do()
		c.post(func() {
			c.loading = false
			c.scrolled(c.scroller.State())
		})
	})
}

func (c *chatView) loadEarlier() {
	c.w.report("Load earlier messages", c.scroller.Prepend(c.elements(c.loaded.Earlier(), false)...))
	far := 0
	for excess := c.loaded.Excess(); far < excess && c.isFar(c.shown[len(c.shown)-1-far].id); far++ {
	}
	if far > 0 {
		c.scroller.SetFollow(false)
		c.loaded.Unload(0, far)
		c.removeUnloaded()
		forgetRemoved(c.w.ui)
	}
}

func (c *chatView) loadLater() {
	c.w.report("Load later messages", c.scroller.Append(c.elements(c.loaded.Later(), true)...))
	c.unloadOldest()
}

// unloadOldest unloads messages from the start of the list that are far away, if there are too many.
func (c *chatView) unloadOldest() {
	far := 0
	for excess := min(c.loaded.Excess(), len(c.shown)); far < excess && c.isFar(c.shown[far].id); far++ {
	}
	if far > 0 {
		c.loaded.Unload(far, 0)
		c.removeUnloaded()
		forgetRemoved(c.w.ui)
	}
}

// remember keeps whether the user opened the widget id.
func (c *chatView) remember(id string) func(bool) {
	return func(open bool) { c.opened[id] = open }
}

// rememberText keeps what the user types in the field id.
func (c *chatView) rememberText(id string) func(string) {
	return func(text string) { c.written[id] = text }
}

// isFar reports whether a message is more than [keepNear] away from what the user sees.
func (c *chatView) isFar(id string) bool {
	away, ok := c.away(id)
	return ok && away > keepNear
}

// toNewest goes to the newest message and follows those that come.
func (c *chatView) toNewest() {
	if c.loaded.ReachNewest() {
		c.rebuild()
		return
	}
	c.scroller.JumpToLatest()
}

func (c *chatView) send(text string) {
	if c.w.dictation.hold(c) {
		c.prompt.SetValue(text)
		return
	}
	if c.attachments.reading > 0 {
		c.prompt.SetValue(text)
		c.w.report("Send", errors.New("your pictures are not ready yet. Send again in a moment"))
		return
	}
	if c.wantsWorktree() {
		c.prompt.SetValue(text)
		c.w.startInWorktree(c, typedGoal())
		return
	}
	err := c.session.SendPictures(text, c.attachments.pictures())
	if err == nil {
		c.attachments.clear()
		c.toNewest()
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
	if c.w.offerWorktree(c, err, typedGoal()) {
		return
	}
	c.w.report("Send", err)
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

// giveBack leaves what the user has in the prompt box with the session, for the next view.
func (c *chatView) giveBack() {
	c.draft, c.pictures = c.prompt.Value(), c.attachments.items
}

// takeBack fills the prompt box with what the user had there before.
func (c *chatView) takeBack() {
	if c.draft != "" {
		c.prompt.SetValue(c.draft)
	}
	for _, picture := range c.pictures {
		c.attachments.show(picture.Attachment, picture.look)
	}
	c.draft, c.pictures = "", nil
}

// close ends the view and its session.
func (c *chatView) close() {
	c.cancel()
	c.liveSession.close()
	c.work.Wait()
}
