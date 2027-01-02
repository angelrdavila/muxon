package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/claims"
	"github.com/angelrdavila/muxon/harness/internal/git"
	"github.com/angelrdavila/muxon/harness/internal/worktree"
)

// Finished reports whether all work of the worktree is merged into [WorktreeList.Base]: nothing
// is uncommitted, and the base has every commit. It is false as long as that is not known. One
// whose folder is gone is finished too if its commits are on a branch.
func (l WorktreeList) Finished(w ProjectWorktree) bool {
	if w.Gone {
		return w.Branch != ""
	}
	return l.Base.Name != "" && w.Commit != "" && w.State != nil && w.State.Uncommitted == 0 && w.State.Incomplete == "" && w.State.Unmerged == 0
}

// Keeps says why [WorktreeList.Delete] would refuse to delete a worktree. It is empty when it
// would not, as far as the list tells.
func (l WorktreeList) Keeps(index int) string {
	if why := l.keepsItself(index); why != "" {
		return why
	}
	if inner := l.inner[index]; len(inner) > 0 {
		return "The worktree " + l.Worktrees[inner[0]].Name() + " is inside it. Delete that one first"
	}
	return ""
}

func (l WorktreeList) keepsItself(index int) string {
	w := l.Worktrees[index]
	switch {
	case w.Main:
		return "It is the repository's own folder, not a worktree"
	case l.here == index:
		return "You are working in it"
	case w.Locked:
		return "It is locked. Unlock it with git worktree unlock first"
	}
	return ""
}

// Deletable returns the worktrees that [WorktreeList.Delete] can delete together, those inside
// of others first. With finished, it returns only those that are [WorktreeList.Finished].
func (l WorktreeList) Deletable(finished bool) []int {
	all := make([]int, len(l.Worktrees))
	for i := range all {
		all[i] = i
	}
	slices.SortStableFunc(all, func(a, b int) int { return cmp.Compare(len(l.Worktrees[b].Root), len(l.Worktrees[a].Root)) })
	var can []int
	for _, i := range all {
		stays := func(inner int) bool { return !slices.Contains(can, inner) }
		if l.keepsItself(i) == "" && (!finished || l.Finished(l.Worktrees[i])) && !slices.ContainsFunc(l.inner[i], stays) {
			can = append(can, i)
		}
	}
	return can
}

// Delete deletes worktrees of the list with all files in them, one after the other. Branches
// stay, and so do the conversations of the sessions. With finished, it looks again and keeps
// those that are not [WorktreeList.Finished] any more. It also keeps one in which a session is
// open. The error names each worktree that stays and says why. deleted counts the others.
func (l WorktreeList) Delete(ctx context.Context, indexes []int, finished bool) (deleted int, err error) {
	var problems []error
	for _, i := range indexes {
		if ctx.Err() != nil {
			return deleted, errors.Join(append(problems, ctx.Err())...)
		}
		if err := l.deleteOne(ctx, l.Worktrees[i], finished); err != nil {
			problems = append(problems, fmt.Errorf("%s in %s: %w", l.Worktrees[i].Name(), l.Worktrees[i].Root, err))
			continue
		}
		deleted++
	}
	return deleted, errors.Join(problems...)
}

func (l WorktreeList) deleteOne(ctx context.Context, w ProjectWorktree, finished bool) error {
	if _, err := os.Lstat(w.Root); err == nil {
		held, err := claims.Clear(w.Root)
		if err != nil {
			return err
		}
		defer held.Release()
	}
	checkouts, err := git.Checkouts(ctx, l.folder)
	if err != nil {
		return err
	}
	now := WorktreeList{Base: l.Base, folder: l.folder}
	index := -1
	for i, c := range checkouts {
		now.Worktrees = append(now.Worktrees, ProjectWorktree{Checkout: c})
		if c.Root == w.Root {
			index = i
		}
	}
	if index < 0 {
		return nil
	}
	now.relate()
	if why := now.Keeps(index); why != "" {
		return errors.New(why)
	}
	if fresh := now.Worktrees[index]; finished {
		if !fresh.Gone {
			if fresh.State, err = now.stateOf(ctx, fresh.Checkout); err != nil {
				return err
			}
		}
		if !now.Finished(fresh) {
			return errors.New("it has work that is not merged: " + now.DescribeState(fresh))
		}
	}
	return worktree.Delete(ctx, l.folder, w.Root)
}

// losses counts worktrees by what is lost or left behind with them.
type losses struct {
	// there have a folder, and unknown are those of them that were not checked yet.
	there, unknown int
	// uncommitted have files that are not committed, unmerged have commits that the base does
	// not have, and loose have commits that are on no branch.
	uncommitted, unmerged, loose int
	sessions                     int
}

func (l WorktreeList) lossesOf(indexes []int) losses {
	var n losses
	for _, i := range indexes {
		w := l.Worktrees[i]
		n.sessions += len(w.Sessions)
		if w.Gone {
			continue
		}
		n.there++
		if w.State == nil {
			n.unknown++
			continue
		}
		if w.State.Uncommitted > 0 || w.State.Incomplete != "" {
			n.uncommitted++
		}
		switch {
		case w.Branch == "" && (w.State.Unmerged > 0 || l.Base.Name == ""):
			n.loose++
		case w.State.Unmerged > 0:
			n.unmerged++
		}
	}
	return n
}

// DescribeDelete says what deleting worktrees of the list does and what would be lost.
func (l WorktreeList) DescribeDelete(indexes []int) string {
	n := l.lossesOf(indexes)
	one := len(indexes) == 1
	var parts []string
	add := func(count int, single, many string) {
		switch {
		case count == 0:
		case one:
			parts = append(parts, single)
		default:
			parts = append(parts, plural(count, "worktree has", "worktrees have")+" "+many)
		}
	}
	switch {
	case n.there == 0:
		parts = append(parts, "The folder is already gone, so git only forgets the worktree.")
		if !one {
			parts[0] = "The folders are already gone, so git only forgets the worktrees."
		}
	case one:
		parts = append(parts, "The folder is deleted for good, also files that git ignores.")
	default:
		parts = append(parts, "The folders are deleted for good, also files that git ignores.")
	}
	add(n.uncommitted, "It has uncommitted files, which are lost.", "uncommitted files, which are lost.")
	add(n.loose, "Its commits are on no branch and can be lost.", "commits that are on no branch and can be lost.")
	add(n.unmerged, "It has commits that are not in "+l.Base.Name+". They stay on its branch.", "commits that are not in "+l.Base.Name+". They stay on their branches.")
	add(n.unknown, "muxon does not know whether it has uncommitted files.", "not been checked yet, so more may be lost.")
	parts = append(parts, "Branches stay.")
	if n.sessions > 0 {
		parts = append(parts, "You can't continue sessions that worked there.")
	}
	return strings.Join(parts, " ")
}

// LosesWork reports whether deleting the worktrees can lose more than files that git ignores.
func (l WorktreeList) LosesWork(indexes []int) bool {
	return slices.ContainsFunc(indexes, func(i int) bool {
		w := l.Worktrees[i]
		if w.Gone {
			return w.Branch == ""
		}
		return w.State == nil || w.State.Uncommitted > 0 || w.State.Incomplete != "" || w.Branch == "" && !l.Finished(w)
	})
}
