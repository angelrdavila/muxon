package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// Checkout is a folder in which a repository has its files: its own folder, or a worktree.
type Checkout struct {
	// Root is the top folder.
	Root string
	// Branch is empty when the checkout is at a commit and not on a branch.
	Branch string
	// Commit is empty when there is no commit yet.
	Commit string
	// Main is set for the folder of the repository itself, which is not a worktree.
	Main bool
	// Locked is set when the user told git to keep the worktree, also while it is gone.
	Locked bool
	// Gone is set when the folder is not there.
	Gone bool
}

// usageExit is how git ends when it does not know an option.
const usageExit = 129

// Checkouts lists the checkouts of the repository that folder is in, whichever program made
// them. The folder of the repository itself comes first. A bare repository has none.
func Checkouts(ctx context.Context, folder string) ([]Checkout, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	at, err := Locate(ctx, folder)
	if err != nil {
		return nil, err
	}
	end := "\x00"
	out, _, err := run(ctx, folder, "", "worktree", "list", "--porcelain", "-z")
	if exit, ok := errors.AsType[*exec.ExitError](err); ok && exit.ExitCode() == usageExit {
		end = "\n"
		out, _, err = run(ctx, folder, "", "worktree", "list", "--porcelain")
	}
	if err != nil {
		return nil, err
	}
	var found []Checkout
	for i, entry := range strings.Split(strings.TrimRight(string(out), end), end+end) {
		c, bare := parseCheckout(strings.Split(entry, end))
		c.Main = i == 0
		if bare {
			continue
		}
		if c.Main {
			if c.Root, err = mainRoot(ctx, at.Top, c.Root); err != nil {
				return nil, err
			}
		}
		_, err := os.Lstat(filepath.Join(c.Root, ".git"))
		c.Gone = errors.Is(err, fs.ErrNotExist)
		found = append(found, c)
	}
	return found, nil
}

func parseCheckout(lines []string) (c Checkout, bare bool) {
	for _, line := range lines {
		name, value, _ := strings.Cut(line, " ")
		switch name {
		case "worktree":
			c.Root = filepath.FromSlash(value)
		case "HEAD":
			if strings.Trim(value, "0") != "" {
				c.Commit = value
			}
		case "branch":
			c.Branch = strings.TrimPrefix(value, "refs/heads/")
		case "locked":
			c.Locked = true
		case "bare":
			bare = true
		}
	}
	return c, bare
}

// mainRoot returns the folder with the files of the repository. Git lists the one with its
// data instead if that is somewhere else, as it is for a submodule. top is a checkout of it.
func mainRoot(ctx context.Context, top, listed string) (string, error) {
	if _, err := os.Lstat(filepath.Join(listed, ".git")); err == nil {
		return listed, nil
	}
	out, _, err := run(ctx, top, "", "rev-parse", "--git-dir", "--git-common-dir")
	if err != nil {
		return "", err
	}
	own, common, _ := strings.Cut(strings.TrimSpace(string(out)), "\n")
	if strings.TrimSpace(own) == strings.TrimSpace(common) {
		return top, nil
	}
	out, _, err = run(ctx, listed, "", "rev-parse", "--show-toplevel")
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if root := strings.TrimSpace(string(out)); err == nil && root != "" {
		return filepath.FromSlash(root), nil
	}
	return listed, nil
}

// Base is where finished work of a repository goes: its default branch, here and in the
// repositories that it was cloned from.
type Base struct {
	// Name is empty when the repository does not tell which branch that is.
	Name string
	// Remote is set when a part of it is known only as of the last fetch.
	Remote bool

	refs []string
}

// FindBase finds the base of a repository from its checkouts. Each remote names its default
// branch. Without one, the branch of the repository's own folder counts.
func FindBase(ctx context.Context, folder string, checkouts []Checkout) (Base, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	refs := func(pattern, format string) ([]string, error) {
		out, _, err := run(ctx, folder, "", "for-each-ref", "--format="+format, pattern)
		return strings.Split(strings.TrimSpace(string(out)), "\n"), err
	}
	heads, err := refs("refs/remotes/**/HEAD", "%(refname) %(symref)")
	if err != nil {
		return Base{}, err
	}
	var base Base
	var names []string
	for _, line := range heads {
		head, target, _ := strings.Cut(strings.TrimSpace(line), " ")
		name, ok := strings.CutPrefix(target, strings.TrimSuffix(head, "HEAD"))
		if !ok || target == "" {
			continue
		}
		base.Remote, base.refs = true, append(base.refs, target)
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	if len(names) == 0 && len(checkouts) > 0 && checkouts[0].Main && checkouts[0].Branch != "" {
		names = []string{checkouts[0].Branch}
	}
	for _, name := range names {
		local, err := refs("refs/heads/"+name, "%(refname) %(upstream)")
		if err != nil {
			return Base{}, err
		}
		for _, line := range local {
			ref, upstream, _ := strings.Cut(strings.TrimSpace(line), " ")
			if ref != "refs/heads/"+name {
				continue
			}
			base.refs = append(base.refs, ref)
			if upstream != "" && !slices.Contains(base.refs, upstream) {
				if _, _, err := run(ctx, folder, "", "rev-parse", "--quiet", "--verify", upstream); err == nil {
					base.Remote, base.refs = true, append(base.refs, upstream)
				}
			}
		}
	}
	if len(base.refs) > 0 {
		base.Name = strings.Join(names, " or ")
	}
	return base, nil
}

// Holds reports whether branch is one that the base stands for.
func (b Base) Holds(branch string) bool {
	return branch != "" && slices.Contains(b.refs, "refs/heads/"+branch)
}

// Unmerged counts the commits of a checkout that the base does not have. It is 0 when the
// base has their changes in other commits, as after a squash or a rebase.
func (b Base) Unmerged(ctx context.Context, c Checkout) (int, error) {
	if c.Commit == "" || len(b.refs) == 0 {
		return 0, nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, _, err := run(ctx, c.Root, "", slices.Concat([]string{"rev-list", "--count", c.Commit, "--not"}, b.refs, []string{"--"})...)
	if err != nil {
		return 0, err
	}
	count, err := strconv.Atoi(strings.TrimSpace(string(out)))
	if err != nil || count == 0 {
		return 0, err
	}
	for _, ref := range b.refs {
		has, err := hasChanges(ctx, c.Root, ref, c.Commit)
		if err != nil {
			return 0, err
		}
		if has {
			return 0, nil
		}
	}
	return count, nil
}

// hasChanges reports whether a merge of commit into ref would change nothing. It is false
// when git can't tell, such as a version that can't merge without a checkout. What git
// writes for the merge goes to a folder that is removed, so the repository stays as it is.
func hasChanges(ctx context.Context, folder, ref, commit string) (bool, error) {
	out, _, err := run(ctx, folder, "", "rev-parse", "--path-format=absolute", "--git-path", "objects")
	if err != nil {
		return false, ctx.Err()
	}
	dir, err := os.MkdirTemp("", "muxon-merge-")
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(dir)
	if err := os.Mkdir(filepath.Join(dir, "info"), 0o700); err != nil {
		return false, err
	}
	if err := os.WriteFile(filepath.Join(dir, "info", "alternates"), []byte(strings.TrimSpace(string(out))+"\n"), 0o600); err != nil {
		return false, err
	}
	merged, _, err := start(ctx, Command{Folder: folder, Args: []string{"merge-tree", "--write-tree", "--no-messages", ref, commit}},
		append(readOnly[:len(readOnly):len(readOnly)], "GIT_OBJECT_DIRECTORY="+dir)...)
	if err != nil {
		return false, ctx.Err()
	}
	tree, _, err := run(ctx, folder, "", "rev-parse", "--quiet", "--verify", ref+"^{tree}")
	if err != nil {
		return false, ctx.Err()
	}
	return strings.TrimSpace(string(merged)) == strings.TrimSpace(string(tree)), nil
}

// CountUncommitted returns how many files [Uncommitted] finds, without reading the new ones.
// incomplete says why there may be more. It is empty when there are not.
func CountUncommitted(ctx context.Context, folder string) (count int, incomplete string, err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	found := Changes{folder: folder}
	for _, step := range []func(context.Context) error{found.locate, found.compare, found.addConflicts} {
		if err := step(ctx); err != nil {
			return 0, "", err
		}
	}
	names, err := found.untracked(ctx)
	if err != nil {
		return 0, "", fmt.Errorf("list new files: %w", err)
	}
	return len(found.Files) + len(names), found.Incomplete, nil
}
