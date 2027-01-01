package ui

import (
	"errors"
	"slices"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/claims"
)

const (
	makeWorktree  = "Start in a worktree"
	aboutWorktree = "The new session gets a git worktree: a copy of the project on a branch of its own. So it can work at the same time as " +
		"other sessions, and the files of the project stay as they are. It starts from the last commit, without changes that are not committed yet."
)

// goalStart starts the goal that waits for a worktree: in the chat that shows the new session,
// or without one if the user looks at something else by then.
type goalStart struct {
	shown  func(*chatView)
	hidden func(*liveSession) error
}

// typedGoal is the goal that is in the prompt box.
func typedGoal() goalStart {
	return goalStart{
		shown: func(c *chatView) {
			text := c.prompt.Value()
			c.prompt.SetValue("")
			c.send(text)
		},
		hidden: func(l *liveSession) error {
			err := l.session.SendPictures(l.draft, picturesOf(l.pictures))
			if err == nil {
				l.draft, l.pictures = "", nil
			}
			return err
		},
	}
}

// designGoal is the goal of the [designButton].
func designGoal() goalStart {
	return goalStart{
		shown:  func(c *chatView) { c.design.start() },
		hidden: func(l *liveSession) error { return l.session.WriteDesign() },
	}
}

// offerWorktree offers a new session in a worktree if err says that another session works in
// the folder of c, and reports whether it did. start starts the goal there.
func (w *Window) offerWorktree(c *chatView, err error, start goalStart) bool {
	if _, busy := errors.AsType[*claims.BusyError](err); !busy || !app.CanHaveWorktree(c.session.Workspace()) {
		return false
	}
	w.ask("Another session works here", err.Error()+".\n\n"+aboutWorktree,
		choice{label: "Cancel"},
		choice{label: makeWorktree, variant: fluidui.Default, do: func() { w.startInWorktree(c, start) }})
	return true
}

// startInWorktree makes a worktree of the project of c, and a new session in it that takes the
// place of c with what the user has set up and typed there. Then start starts the goal, also if
// the user has gone to another session meanwhile. A large project takes a while.
func (w *Window) startInWorktree(c *chatView, start goalStart) {
	from := c.liveSession
	err := w.models.idle()
	if err == nil {
		err = from.session.Ready()
	}
	if errors.Is(err, app.ErrUntrusted) {
		w.askTrust(from.session, func() { w.startInWorktree(c, start) })
		return
	}
	if err != nil {
		w.report(makeWorktree, err)
		return
	}
	project := from.session.Project()
	from.setMoving(true)
	w.projects.making = append(w.projects.making, project)
	w.projects.draw()
	w.closing.Go(func() {
		session, err := w.openInWorktree(from.session)
		posted := w.ui.Post(func() {
			if at := slices.Index(w.projects.making, project); at >= 0 {
				w.projects.making = slices.Delete(w.projects.making, at, at+1)
			}
			from.setMoving(false)
			if err != nil {
				w.ui.Post(from.backToGoal)
				w.report(makeWorktree, err)
				w.projects.draw()
				return
			}
			w.moved(from, session, start)
			w.projects.refresh()
		})
		if !posted && err == nil {
			session.Close()
		}
	})
}

// openInWorktree opens a new session in a new worktree, which goes on as from is set up.
func (w *Window) openInWorktree(from *app.Session) (*app.Session, error) {
	at, err := app.NewWorktree(w.ctx, app.WorktreeOptions{Project: from.Workspace(), Trusted: from.Trusted()})
	if err != nil {
		return nil, err
	}
	session, _, err := w.openSession(app.OpenOptions{
		Workspace: from.Project(), Version: w.opt.Version, Goals: w.goals, Worktree: at, Trusted: from.Trusted(), From: from,
	})
	return session, err
}

// moved lets session, which is in a new worktree, take the place of from, and starts the goal.
func (w *Window) moved(from *liveSession, session *app.Session, start goalStart) {
	if from.over {
		w.closing.Go(session.Close)
		return
	}
	if from.view() == nil {
		l := w.follow(session)
		l.draft, l.pictures = from.draft, from.pictures
		from.draft, from.pictures = "", nil
		session.TakeOver(picturesOf(l.pictures))
		w.report("Send", start.hidden(l))
		if !from.session.Live() {
			w.end(from, nil)
		}
		return
	}
	w.show(session)
	w.projects.reveal = true
	to := w.chat
	to.draft, to.pictures = from.draft, from.pictures
	from.draft, from.pictures = "", nil
	to.takeBack()
	session.TakeOver(to.attachments.pictures())
	start.shown(to)
}

// setMoving says whether a worktree is being made in which the goal of this session starts.
// Until it is there, the user can't change the goal.
func (l *liveSession) setMoving(moving bool) {
	l.moving = moving
	if c := l.view(); c != nil {
		c.place.draw()
	}
	l.mark()
}

// backToGoal moves the focus from the hidden choice of the place to the prompt box, which can
// be used again. It leaves the focus where the user has put it meanwhile.
func (l *liveSession) backToGoal() {
	if c := l.view(); c != nil && slices.Contains([]string{"", "place"}, l.w.ui.Focused()) {
		_ = c.prompt.Focus()
	}
}
