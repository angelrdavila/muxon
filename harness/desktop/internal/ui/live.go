package ui

import (
	"slices"
	"sync/atomic"
	"time"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/process"
)

// processCheck is how long the news about processes wait for more of them.
const processCheck = 200 * time.Millisecond

// liveSession is an open session, whether the window shows it or not. A [chatView] shows it,
// and is made again each time that the user comes back. Its fields belong to the UI thread.
type liveSession struct {
	w       *Window
	session *app.Session
	chat    *state.Chat
	feed    *state.Feed
	// stop ends the news of the session.
	stop func()

	// connecting is the provider that is being connected, or empty.
	connecting string
	// told is what the list of projects shows of the session.
	told state.Activity
	// unseen is set when a goal ended while the window showed something else.
	unseen bool
	// ending is set when the session must not go on after the user leaves it, and over once
	// it is being closed.
	ending, over bool

	// inWorktree is set when the session gets a worktree with its first goal, and placed once
	// the user has chosen whether it does. moving is set while the worktree is being made.
	inWorktree, placed, moving bool
	// waiting is what waits for the folder, or nil.
	waiting *waiting

	// draft and pictures are what the user had in the prompt box, and pages are what the model
	// showed, while the window showed something else.
	draft    string
	pictures []attachment
	pages    []app.PreviewOpened
	// dismissed are the processes whose terminals the user closed.
	dismissed map[*process.Process]bool
	// watched is the process whose terminal was in front, or nil.
	watched *process.Process
}

// follow returns the live session of session, which it makes the first time.
func (w *Window) follow(session *app.Session) *liveSession {
	for _, l := range w.live {
		if l.session == session {
			return l
		}
	}
	l := &liveSession{w: w, session: session, dismissed: map[*process.Process]bool{}}
	l.feed = state.NewFeed(func() { w.ui.Post(l.draw) })
	past, unsubscribe := session.Subscribe(l.feed.Add)
	l.chat = state.NewChat(past)
	var waiting atomic.Bool
	unwatch := session.WatchProcesses(func() {
		if waiting.CompareAndSwap(false, true) {
			time.AfterFunc(processCheck, func() {
				waiting.Store(false)
				w.ui.Post(l.mark)
			})
		}
	})
	l.stop = func() {
		unsubscribe()
		unwatch()
	}
	w.live = append(w.live, l)
	return l
}

// view is the chat on the screen if it shows this session, or nil.
func (l *liveSession) view() *chatView {
	if c := l.w.chat; c != nil && c.liveSession == l {
		return c
	}
	return nil
}

func (l *liveSession) target() target {
	return target{folder: l.session.Project(), session: l.session.ID()}
}

// draw takes the events that arrived since the last call, and shows them if the session is
// on the screen.
func (l *liveSession) draw() {
	if l.over {
		return
	}
	view, ended := l.view(), false
	for _, ev := range l.feed.Take() {
		l.chat.Apply(ev)
		switch ev := ev.(type) {
		case app.PreviewOpened:
			l.pages = append(l.pages, ev)
		case app.GoalStarted:
			l.unseen = false
		case app.GoalFinished:
			l.unseen, ended = view == nil, true
		}
		l.w.projects.follow(ev)
	}
	if view != nil {
		view.sync()
		if ended {
			view.undo.look()
		}
		l.showPages()
	}
	l.mark()
}

// showPages shows the pages of the model that were not on the screen yet.
func (l *liveSession) showPages() {
	for _, page := range l.pages {
		l.w.showPage(page, false)
	}
	l.pages = nil
}

// activity is what the session does.
func (l *liveSession) activity() state.Activity {
	status := l.chat.Status()
	switch {
	case status.Waiting:
		return state.WaitsForUser
	case status.Running, l.moving, l.waiting != nil && l.waiting.late:
		return state.Works
	case l.unseen:
		return state.HasEnded
	case l.session.Live():
		return state.HasProcesses
	}
	return state.Idle
}

// mark brings the list of projects up to date with what the session does.
func (l *liveSession) mark() {
	now := l.activity()
	if l.over || now == l.told {
		return
	}
	l.told = now
	if now == state.WaitsForUser && l.view() == nil {
		l.w.ui.AnnounceAccessibility("“"+l.session.Title()+"” in "+l.where()+" waits for you", true)
	}
	l.w.projects.draw()
}

// note adds a line of the app itself to the chat.
func (l *liveSession) note(text string, failed bool) {
	l.chat.Note(text, failed)
	if view := l.view(); view != nil {
		view.sync()
	}
}

// close ends the session with everything that runs in it. It waits, so it does not run on
// the UI thread.
func (l *liveSession) close() {
	l.stop()
	l.session.Close()
}

// find returns the live session that on names, or nil.
func (w *Window) find(on target) *liveSession {
	at := slices.IndexFunc(w.live, func(l *liveSession) bool {
		return l.session.ID() == on.session && recent.Same(l.session.Project(), on.folder)
	})
	if at < 0 {
		return nil
	}
	return w.live[at]
}

// liveIn returns the sessions of the project in folder that are open, the one that was on
// the screen last at the end.
func (w *Window) liveIn(folder string) []*liveSession {
	return slices.DeleteFunc(slices.Clone(w.live), func(l *liveSession) bool { return !recent.Same(l.session.Project(), folder) })
}

// end closes a session that is not on the screen, away from the UI thread, and then calls
// after, which may be nil.
func (w *Window) end(l *liveSession, after func()) {
	if l.over {
		return
	}
	l.over = true
	w.live = slices.DeleteFunc(w.live, func(other *liveSession) bool { return other == l })
	closed := func() {}
	if l.session.Incognito() {
		closed = w.closeTerminals(l.session.Workspace())
	}
	w.hold(l.target(), func() {
		closed()
		l.close()
		w.reportLeft(l)
		if after != nil {
			after()
		}
	})
}

// goBack shows a live session again.
func (w *Window) goBack(l *liveSession) {
	if l.view() != nil {
		w.showChat()
		return
	}
	w.opening++
	w.showOpening()
	w.show(l.session)
	w.projects.reveal = true
	folder := l.session.Project()
	w.closing.Go(func() {
		if !l.session.Incognito() {
			w.remember(folder)
		}
		w.ui.Post(w.projects.refresh)
	})
}
