package worktree

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/git"
)

// releaseTime is how long a program that was just stopped may take to let go of a worktree.
const releaseTime = 2 * time.Second

// Delete deletes a worktree that any program made, with everything in it, also what is not
// committed. Branches stay. repository is another folder of the same repository. If a program
// uses the worktree in a way that keeps it from being deleted, all of it stays.
//
// A folder that is no worktree any more, because its .git file is gone, keeps its files. Then
// git only forgets the worktree.
func Delete(ctx context.Context, repository, root string) error {
	modules, err := submodules(ctx, root)
	if err != nil {
		return err
	}
	aside, err := moveAside(root)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cleanTime)
	defer cancel()
	if err := forget(ctx, repository, root); err != nil {
		return errors.Join(err, aside.back())
	}
	if !aside.isWorktree {
		return aside.back()
	}
	var problems []error
	for _, m := range modules {
		if err := forget(ctx, m.source, m.root); err != nil {
			problems = append(problems, fmt.Errorf("forget the submodule %s: %w", m.root, err))
		}
	}
	if err := os.RemoveAll(aside.holder); err != nil {
		problems = append(problems, fmt.Errorf("git has forgotten the worktree, but some of its files are left in %s: %w", aside.holder, err))
	}
	return errors.Join(problems...)
}

// forget removes a worktree whose folder is gone from the list of its repository.
func forget(ctx context.Context, repository, root string) error {
	_, err := git.Run(ctx, git.Command{Folder: repository, Args: []string{"worktree", "remove", "--force", filepath.ToSlash(root)}})
	return err
}

// moved is a worktree that is out of its place until it is deleted.
type moved struct {
	// holder is the folder that it is in now, or empty when there was nothing to move.
	holder, root string
	// isWorktree is set when it has a .git file.
	isWorktree bool
}

// moveAside gives the folder another name on the same disk. This changes all of it or nothing,
// and some systems refuse it while a program uses a file there.
func moveAside(root string) (moved, error) {
	if _, err := os.Lstat(root); errors.Is(err, fs.ErrNotExist) {
		return moved{root: root}, nil
	}
	_, err := os.Lstat(filepath.Join(root, ".git"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return moved{}, err
	}
	m := moved{root: root, isWorktree: err == nil}
	if m.holder, err = os.MkdirTemp(filepath.Dir(root), ".muxon-delete-"); err != nil {
		return moved{}, err
	}
	err = os.Rename(root, filepath.Join(m.holder, "w"))
	for end := time.Now().Add(releaseTime); err != nil && time.Now().Before(end); err = os.Rename(root, filepath.Join(m.holder, "w")) {
		time.Sleep(releaseTime / 20)
	}
	if err != nil {
		return moved{}, errors.Join(fmt.Errorf("the folder can't be deleted, maybe because a program uses it: %w", err), os.Remove(m.holder))
	}
	return m, nil
}

// back puts the folder where it was.
func (m moved) back() error {
	if m.holder == "" {
		return nil
	}
	if err := os.Rename(filepath.Join(m.holder, "w"), m.root); err != nil {
		return fmt.Errorf("the files of %s are now in %s: %w", m.root, m.holder, err)
	}
	return os.Remove(m.holder)
}

// submodules finds those in a worktree that are worktrees of other repositories, as [Create]
// makes them, also inside of each other. Their roots are the real paths by which git knows them,
// because it can't find those out any more once the folders are gone.
func submodules(ctx context.Context, root string) ([]checkout, error) {
	if _, err := os.Lstat(filepath.Join(root, ".git")); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	out, err := git.Run(ctx, git.Command{Folder: root, Args: []string{"ls-files", "--stage", "-z"}})
	if err != nil {
		return nil, err
	}
	var found []checkout
	for entry := range strings.SplitSeq(string(out), "\x00") {
		meta, path, _ := strings.Cut(entry, "\t")
		if !strings.HasPrefix(meta, "160000 ") {
			continue
		}
		module := filepath.Join(root, filepath.FromSlash(path))
		if _, err := os.Lstat(filepath.Join(module, ".git")); err != nil {
			continue
		}
		dirs, err := git.Run(ctx, git.Command{Folder: module, Args: []string{"rev-parse", "--path-format=absolute", "--git-dir", "--git-common-dir", "--show-toplevel"}})
		if err != nil {
			return nil, err
		}
		paths := strings.Split(line(dirs), "\n")
		if len(paths) != 3 {
			return nil, fmt.Errorf("git does not say where the submodule %s belongs: %q", module, paths)
		}
		if own, common := strings.TrimSpace(paths[0]), strings.TrimSpace(paths[1]); own != common {
			found = append(found, checkout{source: filepath.FromSlash(common), root: strings.TrimSpace(paths[2])})
		}
		inner, err := submodules(ctx, module)
		if err != nil {
			return nil, err
		}
		found = append(found, inner...)
	}
	return found, nil
}
