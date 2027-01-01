// Package worktree makes git worktrees, in which a session can work beside another one of the
// same project. It writes to the repository of the project, but leaves its files, its index
// and its branches as they are. Callers must only use it in a folder that the user trusts,
// for the reasons that package git gives.
package worktree

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/git"
)

const (
	// cleanTime is how long the removal of a worktree may take.
	cleanTime = time.Minute
	// nameLength is how many characters of the name of a project are in the path of its
	// worktrees. Paths are kept short, because programs on Windows can fail with long ones.
	nameLength = 24
	// branchTries is how many names are tried for a branch.
	branchTries = 10
)

var (
	// ErrNoCommits is returned for a repository without a commit.
	ErrNoCommits = errors.New("the repository has no commit yet, and a worktree starts from one. Commit something first")
	// ErrNotThere is returned when the project is a folder that the worktree would not have.
	ErrNotThere = errors.New("the last commit does not have the folder of the project, so a worktree would not have it either. Commit it first")
)

// ConflictError means that uncommitted changes can't be copied, because a merge is not finished.
type ConflictError struct{ File string }

func (e *ConflictError) Error() string {
	return "the project has a merge conflict in " + e.File + ". Resolve it first, or start without the uncommitted changes"
}

// Options says what [Create] makes.
type Options struct {
	// Project is the folder to work on. It can be a part of a repository.
	Project string
	// Root is the folder of the new worktree. It must not exist. See [Path].
	Root string
	// Name names the branch.
	Name string
	// Uncommitted copies the changes of the project that are not committed, also new files,
	// but not those that git ignores.
	Uncommitted bool
}

// Worktree is one that [Create] made.
type Worktree struct {
	// Root is its top folder, and Folder is the one that corresponds to the project.
	Root, Folder string
	// Branch is the new branch, and Commit is where it starts.
	Branch, Commit string
	// Problems say what the worktree lacks.
	Problems []string

	// source is the top folder of the repository of the project.
	source    string
	checkouts []checkout
}

// checkout is the worktree of one repository: that of the project, or of a submodule.
type checkout struct {
	source, root string
	commit       string
	// tree has the files that the worktree started with.
	tree string
}

// Path is where the worktree of a session goes: in muxon's home folder, because programs that
// look for settings in the folders above would find those of the project if it was in there.
func Path(project, session string) (string, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return "", err
	}
	name := []rune(strings.Trim(filepath.Base(project), `/\:. `))
	short := strings.TrimRight(string(name[:min(len(name), nameLength)]), ". ")
	return filepath.Abs(filepath.Join(home, "worktrees", cmp.Or(short, "project"), session))
}

// Create makes a worktree on a new branch, which starts at the commit that the project is at.
// Submodules that the project has are there too, as worktrees of their own repositories, so
// nothing is downloaded. After an error, nothing of the worktree is left.
func Create(ctx context.Context, opt Options) (made *Worktree, err error) {
	at, err := git.Locate(ctx, opt.Project)
	if err != nil {
		return nil, err
	}
	commit, err := head(ctx, at.Top)
	if err != nil {
		return nil, err
	}
	if _, err := os.Lstat(opt.Root); !errors.Is(err, fs.ErrNotExist) {
		return nil, cmp.Or(err, fmt.Errorf("%s: %w", opt.Root, fs.ErrExist))
	}
	w := &Worktree{Root: opt.Root, Commit: commit, source: at.Top}
	defer func() {
		if err != nil {
			err = errors.Join(err, w.Remove(ctx))
		}
	}()
	if err := os.MkdirAll(filepath.Dir(opt.Root), 0o700); err != nil {
		return nil, err
	}
	if w.Branch, err = newBranch(ctx, at.Top, opt.Name, commit); err != nil {
		return nil, err
	}
	if err := w.add(ctx, checkout{source: at.Top, root: opt.Root, commit: commit}, opt.Uncommitted); err != nil {
		return nil, err
	}
	w.Folder = filepath.Join(opt.Root, filepath.FromSlash(at.Inside))
	if info, err := os.Stat(w.Folder); err != nil || !info.IsDir() {
		return nil, ErrNotThere
	}
	return w, nil
}

// head returns the commit that a checkout is at.
func head(ctx context.Context, folder string) (string, error) {
	out, err := git.Run(ctx, git.Command{Folder: folder, Args: []string{"rev-parse", "--quiet", "--verify", "HEAD^{commit}"}})
	if exit, ok := exitCode(err); ok && exit == 1 {
		return "", ErrNoCommits
	}
	return line(out), err
}

// newBranch makes a branch in the repository of folder. It never moves one that is there. A
// branch can also keep others from being made: with one named muxon, there can be none that
// starts with muxon/.
func newBranch(ctx context.Context, folder, name, commit string) (string, error) {
	var last error
	for try := range branchTries {
		branch := "muxon/" + name
		if try > 0 {
			branch = "muxon-" + name
		}
		if try > 1 {
			branch += "-" + strconv.Itoa(try)
		}
		_, err := git.Run(ctx, git.Command{Folder: folder, Args: []string{"update-ref", "-m", "muxon: new worktree", "refs/heads/" + branch, commit, ""}})
		if err == nil {
			return branch, nil
		}
		if _, ended := exitCode(err); !ended {
			return "", err
		}
		last = err
	}
	return "", fmt.Errorf("no branch could be made for the worktree: %w", last)
}

// add makes the worktree of one repository, and then those of the submodules in it.
func (w *Worktree) add(ctx context.Context, c checkout, uncommitted bool) (err error) {
	c.tree = c.commit + "^{tree}"
	if uncommitted {
		if c.tree, err = snapshot(ctx, c.source); err != nil {
			return err
		}
	}
	if c.tree, err = resolve(ctx, c.source, c.tree); err != nil {
		return err
	}
	args := []string{"worktree", "add", "--quiet", c.root, w.Branch}
	if len(w.checkouts) > 0 {
		args = []string{"worktree", "add", "--quiet", "--detach", c.root, c.commit}
	}
	w.checkouts = append(w.checkouts, c)
	if _, err := git.Run(ctx, git.Command{Folder: c.source, Args: args}); err != nil {
		return err
	}
	if uncommitted {
		for _, args := range [][]string{{"read-tree", "-m", "-u", "HEAD", c.tree}, {"reset", "--quiet"}} {
			if _, err := git.Run(ctx, git.Command{Folder: c.root, Args: args}); err != nil {
				return fmt.Errorf("copy the uncommitted changes: %w", err)
			}
		}
	}
	return w.addSubmodules(ctx, c, uncommitted)
}

// addSubmodules fills the submodules of c that its source has. The others stay empty, as they
// are there.
func (w *Worktree) addSubmodules(ctx context.Context, c checkout, uncommitted bool) error {
	out, err := git.Run(ctx, git.Command{Folder: c.source, Args: []string{"ls-tree", "-r", "-z", c.tree}})
	if err != nil {
		return err
	}
	for entry := range strings.SplitSeq(string(out), "\x00") {
		meta, path, _ := strings.Cut(entry, "\t")
		commit, isModule := strings.CutPrefix(meta, "160000 commit ")
		if !isModule {
			continue
		}
		source := filepath.Join(c.source, filepath.FromSlash(path))
		if _, err := os.Lstat(filepath.Join(source, ".git")); err != nil {
			continue
		}
		if _, err := resolve(ctx, source, commit+"^{commit}"); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			w.Problems = append(w.Problems, "The submodule "+path+" is empty, because the project does not have its commit "+commit+" yet.")
			continue
		}
		module := checkout{source: source, root: filepath.Join(c.root, filepath.FromSlash(path)), commit: commit}
		if err := w.add(ctx, module, uncommitted); err != nil {
			return fmt.Errorf("submodule %s: %w", path, err)
		}
	}
	return nil
}

func resolve(ctx context.Context, folder, name string) (string, error) {
	out, err := git.Run(ctx, git.Command{Folder: folder, Args: []string{"rev-parse", "--quiet", "--verify", name}})
	return line(out), err
}

// records are the files that muxon writes about its sessions in a project. They stay there.
var records = []string{"sessions/", "shadow/", "mockups/", "eval/", "history.sqlite*"}

// snapshot saves the files of a repository as they are now, and returns their tree. It works
// on a copy of the index. The saved files are not in any branch, so git removes them later.
func snapshot(ctx context.Context, top string) (string, error) {
	out, err := git.Run(ctx, git.Command{Folder: top, Args: []string{"ls-files", "--unmerged", "-z"}})
	if err != nil {
		return "", err
	}
	if _, file, unmerged := strings.Cut(string(out), "\t"); unmerged {
		file, _, _ = strings.Cut(file, "\x00")
		return "", &ConflictError{File: file}
	}
	dir, err := os.MkdirTemp("", "muxon-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	index := filepath.Join(dir, "index")
	if err := git.CopyIndex(ctx, top, index); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	if _, err := git.Run(ctx, git.Command{Folder: top, Index: index, Args: []string{"add", "--update"}}); err != nil {
		return "", err
	}
	list := []string{"ls-files", "--others", "--exclude-standard", "-z"}
	for _, record := range records {
		list = append(list, "--exclude=**/.muxon/"+record)
	}
	out, err = git.Run(ctx, git.Command{Folder: top, Index: index, Args: list})
	if err != nil {
		return "", err
	}
	files := slices.DeleteFunc(strings.SplitAfter(string(out), "\x00"), func(name string) bool { return strings.HasSuffix(name, "/\x00") })
	add := git.Command{Folder: top, Index: index, Input: strings.NewReader(strings.Join(files, "")), Args: []string{"update-index", "--add", "--remove", "-z", "--stdin"}}
	if _, err := git.Run(ctx, add); err != nil {
		return "", err
	}
	out, err = git.Run(ctx, git.Command{Folder: top, Index: index, Args: []string{"write-tree"}})
	return line(out), err
}

// Untouched reports whether the worktree is still as [Create] made it, so that nothing is lost
// with it. Files that git ignores count too.
func (w *Worktree) Untouched(ctx context.Context) (bool, error) {
	for _, c := range w.checkouts {
		commit, err := head(ctx, c.root)
		if err != nil || commit != c.commit {
			return false, err
		}
		tree, err := snapshot(ctx, c.root)
		if err != nil || tree != c.tree {
			return false, err
		}
		out, err := git.Run(ctx, git.Command{Folder: c.root, Args: []string{"ls-files", "--others", "--ignored", "--exclude-standard", "-z"}})
		if err != nil {
			return false, err
		}
		for name := range strings.SplitSeq(string(out), "\x00") {
			if name != "" && !strings.Contains("/"+name, "/.muxon/shadow/") {
				return false, nil
			}
		}
	}
	return true, nil
}

// Remove removes the worktree with everything in it, and its branch if that has no new commit.
// It also runs when ctx is over, because half a worktree is of no use.
func (w *Worktree) Remove(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanTime)
	defer cancel()
	var problems []error
	for _, c := range slices.Backward(w.checkouts) {
		if _, err := os.Lstat(filepath.Join(c.root, ".git")); errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if _, err := git.Run(ctx, git.Command{Folder: c.source, Args: []string{"worktree", "remove", "--force", c.root}}); err != nil {
			problems = append(problems, err)
		}
	}
	if len(w.checkouts) > 0 {
		problems = append(problems, os.RemoveAll(w.Root))
	}
	if w.Branch != "" {
		if _, err := git.Run(ctx, git.Command{Folder: w.source, Args: []string{"update-ref", "-d", "refs/heads/" + w.Branch, w.Commit}}); err != nil {
			problems = append(problems, err)
		}
	}
	_ = os.Remove(filepath.Dir(w.Root))
	return errors.Join(problems...)
}

func exitCode(err error) (int, bool) {
	exit, ok := errors.AsType[interface {
		error
		ExitCode() int
	}](err)
	if !ok {
		return 0, false
	}
	return exit.ExitCode(), true
}

func line(out []byte) string { return strings.TrimSpace(string(out)) }
