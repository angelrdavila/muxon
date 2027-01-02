package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/git"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/reach"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/worktree"
)

// inspectAtOnce is how many worktrees [WorktreeList.Inspect] looks into at the same time.
const inspectAtOnce = 4

// ProjectWorktree is a folder in which the repository of a project has its files: a worktree,
// whichever program made it, or the repository's own folder.
type ProjectWorktree struct {
	git.Checkout
	// Sessions work here, the last used one first and those that are archived at the end.
	Sessions []SessionInfo
	// State is nil until [WorktreeList.Inspect] knows it, and Usage too.
	State *WorktreeState
	Usage *worktree.Usage
	// StateErr and UsageErr say why one of them can't be found out.
	StateErr, UsageErr error
}

// WorktreeState says what would be lost with a worktree, apart from files that git ignores.
type WorktreeState struct {
	// Uncommitted is how many files are not as in the last commit. Incomplete says why there
	// may be more, and is empty when there are not.
	Uncommitted int
	Incomplete  string
	// Unmerged is how many commits have changes that [WorktreeList.Base] does not have.
	Unmerged int
}

// WorktreeList are the worktrees of the repository of a project.
type WorktreeList struct {
	// Worktrees starts with the repository's own folder, unless it has no files.
	Worktrees []ProjectWorktree
	// Base is the branch that finished work goes to.
	Base git.Base

	// folder is the one that the list was made for, and here is the index of the worktree that
	// it is in, or -1. inner are for each worktree those that are inside it.
	folder string
	here   int
	inner  [][]int
}

// Worktrees lists the worktrees of the repository that folder is in, with their sessions.
// [WorktreeList.Inspect] finds out the rest, which takes longer. It returns [ErrUntrusted]
// unless the user trusts the folder, for now as trusted says or for good, because the settings
// of a repository can name programs that git runs. [git.ErrNoRepository] and
// [git.ErrNotInstalled] say that there can't be any.
// It returns [ErrNoProject] for the folder of a chat without a project.
func Worktrees(ctx context.Context, folder string, trusted bool) (WorktreeList, error) {
	if IsNoProject(folder) {
		return WorktreeList{}, ErrNoProject
	}
	if !git.InRepository(folder) {
		return WorktreeList{}, git.ErrNoRepository
	}
	if !trusted && !security.IsTrustedRoot(folder) {
		own, err := WorktreeOf(ctx, folder)
		if err != nil {
			return WorktreeList{}, err
		}
		if !own.trustedNow() {
			return WorktreeList{}, ErrUntrusted
		}
	}
	checkouts, err := git.Checkouts(ctx, folder)
	if err != nil {
		return WorktreeList{}, err
	}
	list := WorktreeList{Worktrees: make([]ProjectWorktree, len(checkouts)), folder: folder}
	if list.Base, err = git.FindBase(ctx, folder, checkouts); err != nil {
		return WorktreeList{}, err
	}
	roots := make([]string, len(checkouts))
	for i, c := range checkouts {
		roots[i] = c.Root
	}
	database, err := db.Open()
	if err != nil {
		return WorktreeList{}, err
	}
	defer func() { _ = database.Close() }()
	sessions, err := database.SessionsIn(ctx, roots)
	if err != nil {
		return WorktreeList{}, err
	}
	for i, c := range checkouts {
		list.Worktrees[i].Checkout = c
		for _, s := range sessions[c.Root] {
			if s.Deleted {
				continue
			}
			list.Worktrees[i].Sessions = append(list.Worktrees[i].Sessions, sessionInfo(s))
		}
	}
	list.relate()
	return list, nil
}

// relate finds out where the worktrees are, which needs the disk.
func (l *WorktreeList) relate() {
	l.here, l.inner = l.At(l.folder), make([][]int, len(l.Worktrees))
	folders := make([]fs.FileInfo, len(l.Worktrees))
	for i, w := range l.Worktrees {
		if info, err := os.Stat(w.Root); err == nil {
			folders[i] = info
		}
	}
	for i, w := range l.Worktrees {
		if folders[i] == nil || w.Gone {
			continue
		}
		for at := filepath.Dir(w.Root); ; at = filepath.Dir(at) {
			if info, err := os.Stat(at); err == nil {
				for outer, folder := range folders {
					if folder != nil && os.SameFile(info, folder) {
						l.inner[outer] = append(l.inner[outer], i)
					}
				}
			}
			if at == filepath.Dir(at) {
				break
			}
		}
	}
}

// Worktrees is [Worktrees] for the project of the session.
func (s *Session) Worktrees(ctx context.Context) (WorktreeList, error) {
	return Worktrees(ctx, s.opt.Workspace, s.Trusted())
}

// At returns the index of the worktree that folder is in, or -1.
func (l WorktreeList) At(folder string) int {
	for at := folder; ; at = filepath.Dir(at) {
		for i, w := range l.Worktrees {
			if sameFolder(at, w.Root) {
				return i
			}
		}
		if at == filepath.Dir(at) {
			return -1
		}
	}
}

// Here is [WorktreeList.At] with what muxon remembers of the folders. It does not touch them, so it
// is for where the user waits.
func (l WorktreeList) Here(folder string) int {
	if folder == l.folder && len(l.Worktrees) > 0 {
		return l.here
	}
	for at := reach.Resolved(folder); ; at = filepath.Dir(at) {
		if i := slices.IndexFunc(l.Worktrees, func(w ProjectWorktree) bool { return reach.Same(at, w.Root) }); i >= 0 || at == filepath.Dir(at) {
			return i
		}
	}
}

// Inspect finds the state and the size of the worktrees. It calls found each time that it
// knows more of one, never twice at once, and returns when it is done or ctx is.
func (l WorktreeList) Inspect(ctx context.Context, found func(index int, w ProjectWorktree)) {
	var telling sync.Mutex
	tell := func(i int, w ProjectWorktree) {
		telling.Lock()
		defer telling.Unlock()
		if ctx.Err() == nil {
			found(i, w)
		}
	}
	var work sync.WaitGroup
	defer work.Wait()
	places := make(chan struct{}, inspectAtOnce)
	for i, w := range slices.Clone(l.Worktrees) {
		if w.Gone {
			continue
		}
		select {
		case places <- struct{}{}:
		case <-ctx.Done():
			return
		}
		work.Go(func() {
			defer func() { <-places }()
			w.State, w.StateErr = l.stateOf(ctx, w.Checkout)
			tell(i, w)
			usage, err := worktree.Measure(ctx, w.Root, l.others(i))
			w.Usage, w.UsageErr = &usage, err
			if err != nil {
				w.Usage = nil
			}
			tell(i, w)
		})
	}
}

func (l WorktreeList) stateOf(ctx context.Context, c git.Checkout) (*WorktreeState, error) {
	var state WorktreeState
	var err error
	if state.Uncommitted, state.Incomplete, err = git.CountUncommitted(ctx, c.Root); err != nil {
		return nil, err
	}
	if state.Unmerged, err = l.Base.Unmerged(ctx, c); err != nil {
		return nil, err
	}
	return &state, nil
}

// others are the folders of all worktrees but one.
func (l WorktreeList) others(index int) []string {
	var roots []string
	for i, w := range l.Worktrees {
		if i != index {
			roots = append(roots, w.Root)
		}
	}
	return roots
}

// Name is what to call the worktree: its branch, or its commit when it is not on one.
func (w ProjectWorktree) Name() string {
	switch {
	case w.Branch != "":
		return w.Branch
	case w.Commit != "":
		return "no branch, at " + w.Commit[:min(len(w.Commit), 7)]
	default:
		return filepath.Base(w.Root)
	}
}

// DescribeState says what is only in a worktree of the list.
func (l WorktreeList) DescribeState(w ProjectWorktree) string {
	switch {
	case w.Gone && w.Locked:
		return "The folder is not there, and git keeps the worktree because it is locked"
	case w.Gone:
		return "The folder is gone"
	case w.StateErr != nil:
		return "Could not be checked: " + w.StateErr.Error()
	case w.State == nil:
		return "Checking…"
	}
	text := "Nothing uncommitted"
	if w.State.Uncommitted > 0 {
		text = plural(w.State.Uncommitted, "uncommitted file", "uncommitted files")
	}
	if w.State.Incomplete != "" {
		text += ", maybe not all: " + w.State.Incomplete
	}
	switch {
	case w.Commit == "":
		return text + " · No commit yet"
	case l.Base.Name == "" || l.Base.Holds(w.Branch):
		return text
	case w.State.Unmerged > 0:
		return text + " · " + plural(w.State.Unmerged, "commit", "commits") + " not in " + l.Base.Name
	default:
		return text + " · All commits in " + l.Base.Name
	}
}

// DescribeUsage says how large a worktree is and when something changed there.
func (w ProjectWorktree) DescribeUsage(now time.Time) string {
	switch {
	case w.Gone:
		return ""
	case w.UsageErr != nil:
		return "Could not be measured: " + w.UsageErr.Error()
	case w.Usage == nil:
		return "Measuring…"
	}
	text := Size(w.Usage.Bytes)
	if w.Usage.Partial {
		text = "At least " + text
	}
	if !w.Usage.Changed.IsZero() {
		text += " · Changed " + Ago(w.Usage.Changed, now)
	}
	return text
}

// DescribeSessions names the session that was used last, and says how many others there are.
func (w ProjectWorktree) DescribeSessions() string {
	if len(w.Sessions) == 0 {
		return ""
	}
	text := "Session without a goal"
	if last := w.Sessions[0]; last.Title != "" {
		text = "“" + last.Title + "”"
	}
	if w.Sessions[0].Archived {
		text += " (archived)"
	}
	if more := len(w.Sessions) - 1; more > 0 {
		text += fmt.Sprintf(" and %d more", more)
	}
	return text
}

// Describe sums up the worktrees without the repository's own folder.
func (l WorktreeList) Describe() string {
	var bytes int64
	all, there, checked, measured, uncommitted, unmerged := 0, 0, 0, 0, 0, 0
	for _, w := range l.Worktrees {
		if w.Main {
			continue
		}
		all++
		if w.Gone {
			continue
		}
		there++
		if w.State != nil {
			checked++
			uncommitted += min(w.State.Uncommitted, 1)
			unmerged += min(w.State.Unmerged, 1)
		}
		if w.Usage != nil {
			measured++
			bytes += w.Usage.Bytes
		}
	}
	if all == 0 {
		return "No worktrees besides the folder of the project"
	}
	parts := []string{plural(all, "worktree", "worktrees")}
	if there > 0 && measured == there {
		parts = append(parts, Size(bytes))
	}
	if uncommitted > 0 {
		parts = append(parts, fmt.Sprintf("%d with uncommitted files", uncommitted))
	}
	if unmerged > 0 {
		parts = append(parts, fmt.Sprintf("%d with commits not in %s", unmerged, l.Base.Name))
	}
	if there > 0 && checked == there && uncommitted == 0 {
		parts = append(parts, "nothing uncommitted")
	}
	if gone := all - there; gone > 0 {
		parts = append(parts, fmt.Sprintf("%d without a folder", gone))
	}
	return strings.Join(parts, " · ")
}

// DescribeBase says what the commits are compared with.
func (l WorktreeList) DescribeBase() string {
	switch {
	case l.Base.Name == "":
		return "The repository does not say which branch is its main one, so commits are not compared."
	case l.Base.Remote:
		return "Commits are compared with " + l.Base.Name + " as of the last fetch."
	default:
		return "Commits are compared with " + l.Base.Name + "."
	}
}

// DescribeWorktreesError says why there is no list, as a sentence for the user.
func DescribeWorktreesError(err error) string {
	switch {
	case errors.Is(err, ErrUntrusted):
		return "A repository can make git run programs, so muxon uses git only in a folder that you trust."
	case errors.Is(err, ErrNoProject):
		return "This chat has no project, so it has no git repository and no worktrees."
	case errors.Is(err, git.ErrNoRepository):
		return "This folder is not in a git repository, so it has no worktrees."
	case errors.Is(err, git.ErrNotInstalled):
		return "muxon did not find the git program, so it can't list worktrees."
	default:
		return "The worktrees could not be listed: " + err.Error()
	}
}

// Size writes a number of bytes the way that people read it, such as "16.2 MB".
func Size(bytes int64) string { return preview.Size(bytes) }

// Ago says how long before now something was, such as "16 hours ago", or the date when that is
// a week or more. It is empty without a time.
func Ago(at, now time.Time) string {
	past := now.Sub(at)
	switch {
	case at.IsZero():
		return ""
	case past < time.Minute:
		return "just now"
	case past < time.Hour:
		return plural(int(past.Minutes()), "minute", "minutes") + " ago"
	case past < 24*time.Hour:
		return plural(int(past.Hours()), "hour", "hours") + " ago"
	case past < 7*24*time.Hour:
		return plural(int(past.Hours()/24), "day", "days") + " ago"
	default:
		return at.Format("Jan 2, 2006")
	}
}
