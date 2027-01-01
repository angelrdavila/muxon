package checkpoint

import (
	"bytes"
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// oldRefs has the snapshots that muxon 0.2.0 and older made at the start of a session, in
// the repository of the user. The next part of their name is the session ID.
const oldRefs = "refs/muxon/sessions/"

// OwnFolder returns a folder that muxon has in the .muxon folder of a workspace. The error
// wraps [fs.ErrNotExist] when there is none. A folder that is reached through a link is an
// error too, because it can belong to another workspace.
func OwnFolder(root string, names ...string) (string, error) {
	folder := root
	for _, name := range append([]string{".muxon"}, names...) {
		folder = filepath.Join(folder, name)
		info, err := os.Lstat(folder)
		if err != nil {
			return "", err
		}
		if !info.IsDir() {
			return "", fmt.Errorf("%s is a link or a file, not a folder, so muxon deletes nothing there", folder)
		}
	}
	return folder, nil
}

// Forget removes the refs that keep the snapshots of a session from being pruned. The
// snapshots themselves share their files with those of other sessions, so they stay
// until [Prune].
func Forget(ctx context.Context, root, sessionID string) error {
	return errors.Join(forgetStart(ctx, root, sessionID), forgetOld(ctx, root, sessionID))
}

func forgetStart(ctx context.Context, root, sessionID string) error {
	dir, err := OwnFolder(root, "shadow", "git")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	ref := startRefs + hex.EncodeToString([]byte(sessionID))
	if !mayHave(dir, ref) {
		return nil
	}
	if _, err := newShadow(root, "").git(ctx, nil, "update-ref", "--no-deref", "-d", ref); err != nil {
		return fmt.Errorf("remove the snapshot of the project in %s: %w", dir, err)
	}
	return nil
}

func forgetOld(ctx context.Context, root, sessionID string) error {
	repo := filepath.Join(root, ".git")
	prefix := oldRefs + sessionID + "/"
	if !mayHave(repo, prefix) {
		return nil
	}
	git := func(args ...string) (string, error) {
		cmd := subproc.Command(ctx, "git", args...)
		cmd.Dir = root
		cmd.Env = subproc.WithoutGit(os.Environ())
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("remove the snapshots of an older muxon in %s: git %s: %w: %s", repo, args[0], err, strings.TrimSpace(stderr.String()))
		}
		return string(out), nil
	}
	refs, err := git("for-each-ref", "--format=%(refname)", oldRefs)
	if err != nil {
		return err
	}
	for _, ref := range strings.Fields(refs) {
		if strings.HasPrefix(ref, prefix) {
			if _, err := git("update-ref", "--no-deref", "-d", ref); err != nil {
				return err
			}
		}
	}
	return nil
}

// mayHave reports whether the git folder of a repository can have a ref whose name starts
// with prefix. It needs no git, so that a computer without git gets no error about refs
// that were never there. It is sure only for refs in files, the common format.
func mayHave(repo, prefix string) bool {
	info, err := os.Stat(repo)
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	if !info.IsDir() {
		return true
	}
	if _, err := os.Lstat(filepath.Join(repo, "reftable")); err == nil {
		return true
	}
	if _, err := os.Lstat(filepath.Join(repo, filepath.FromSlash(prefix))); err == nil {
		return true
	}
	packed, err := os.ReadFile(filepath.Join(repo, "packed-refs"))
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	return slices.ContainsFunc(strings.Fields(string(packed)), func(name string) bool { return strings.HasPrefix(name, prefix) })
}
