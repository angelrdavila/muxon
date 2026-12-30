package ui

import (
	"errors"
	"slices"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/claims"
)

const aboutWorktree = "The new session gets a git worktree: a copy of the project on a branch of its own. So it can work at the same time as " +
	"other sessions, and the files of the project stay as they are."

// askWorktree asks what a new session in a worktree of folder starts with, and opens it.
func (w *Window) askWorktree(folder string) {
	w.chooseWorktree("New session in a worktree", aboutWorktree, target{folder: folder}, app.WorktreeOptions{Project: folder}, func(bool) {})
}

// chooseWorktree asks whether a new worktree gets the uncommitted changes, and opens a session
// in it that is listed under the project of to.
func (w *Window) chooseWorktree(title, text string, to target, opt app.WorktreeOptions, then func(shown bool)) {
	start := func(uncommitted bool) func() {
		return func() {
			opt.Uncommitted = uncommitted
			w.makeWorktree(to, opt, then)
		}
	}
	w.ask(title, text+"\n\nIt can start from the last commit, or also with the changes that are not committed yet.",
		choice{label: "Cancel"},
		choice{label: "From the last commit", variant: fluidui.Secondary, do: start(false)},
		choice{label: "With the changes", variant: fluidui.Default, do: start(true)})
}

// makeWorktree opens a new session in a new worktree. The list of projects says so until it is
// there, because a large project takes a while.
func (w *Window) makeWorktree(to target, opt app.WorktreeOptions, then func(shown bool)) {
	v := w.projects
	v.making = append(v.making, to.folder)
	v.draw()
	w.loadIn(to, &opt, func(shown bool) {
		w.madeWorktree(to.folder)
		then(shown)
	})
}

func (w *Window) madeWorktree(folder string) {
	v := w.projects
	if at := slices.Index(v.making, folder); at >= 0 {
		v.making = slices.Delete(v.making, at, at+1)
		v.draw()
	}
}

// askProjectTrust asks whether the user trusts a project, and then makes a worktree of it.
func (w *Window) askProjectTrust(to target, opt app.WorktreeOptions, then func(shown bool)) {
	w.madeWorktree(to.folder)
	w.askTrustIn(opt.Project, app.TrustNotice, func(save bool) {
		opt.Trusted = true
		if save {
			if err := app.TrustProject(opt.Project); err != nil {
				w.report(trustNotSaved, err)
			}
		}
		w.makeWorktree(to, opt, then)
	})
}

// offerWorktree offers a new session in a worktree if err says that another session works in
// the folder of c, and reports whether it did. The new session gets what is in the prompt box
// of c. If the user did not change that meanwhile, goOn starts the goal there.
func (w *Window) offerWorktree(c *chatView, err error, goOn func(c *chatView, text string)) bool {
	if _, busy := errors.AsType[*claims.BusyError](err); !busy || !app.CanHaveWorktree(c.session.Workspace()) {
		return false
	}
	from, text := c.liveSession, c.prompt.Value()
	opt := app.WorktreeOptions{Project: c.session.Workspace(), Trusted: c.session.Trusted()}
	about := err.Error() + ".\n\n" + aboutWorktree + " The changes that are not committed can include work that the other session has not finished."
	w.chooseWorktree("Another session works here", about, target{folder: c.session.Project()}, opt, func(shown bool) {
		if !shown {
			return
		}
		to := w.chat
		to.draft, to.pictures = from.draft, from.pictures
		from.draft, from.pictures = "", nil
		same := to.draft == text
		to.takeBack()
		to.session.TakeOver(to.attachments.pictures())
		if same {
			goOn(to, text)
		}
	})
	return true
}
