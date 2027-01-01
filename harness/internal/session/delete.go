package session

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
)

// ErrID means that something is not the id of a session.
var ErrID = errors.New("not a session id")

// CheckID returns [ErrID] unless id is a name that a session's folder can have on every
// system. Check an id from outside before making a path of it.
func CheckID(id string) error {
	if id == "." || !filepath.IsLocal(id) || strings.ContainsAny(id, "/\\\x00") {
		return fmt.Errorf("%w: %q", ErrID, id)
	}
	return nil
}

// Delete removes what a session has in its workspace: its folder, with the trace and the
// undo history, and the refs of its snapshots. It follows no links, and leaves everything
// else alone. When it can't remove something, it goes on with the rest and returns an
// error for each. Without the folder of the workspace there is nothing to remove, but
// that is an error too, because the folder can be on a disk that is not connected.
func Delete(ctx context.Context, workspace, id string) error {
	if err := CheckID(id); err != nil {
		return err
	}
	if _, err := os.Stat(workspace); err != nil {
		return fmt.Errorf("the folder of the project can't be opened: %w", err)
	}
	if _, err := checkpoint.OwnFolder(workspace); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return errors.Join(checkpoint.Forget(ctx, workspace, id), deleteFolder(workspace, id))
}

func deleteFolder(workspace, id string) error {
	sessions, err := checkpoint.OwnFolder(workspace, "sessions")
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	folder := filepath.Join(sessions, id)
	entries, err := os.ReadDir(sessions)
	if err != nil {
		return err
	}
	// On some systems, names that differ only in case are one folder. It belongs to the
	// session that has exactly its name.
	at := slices.IndexFunc(entries, func(e fs.DirEntry) bool { return e.Name() == id })
	if at < 0 {
		return nil
	}
	if !entries[at].IsDir() {
		return fmt.Errorf("%s is a link or a file, not a folder, so muxon deletes nothing there", folder)
	}
	root, err := os.OpenRoot(sessions)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	err = root.RemoveAll(id)
	var reason *fs.PathError
	if errors.As(err, &reason) {
		err = reason.Err
	}
	if err != nil {
		return fmt.Errorf("%s can't be removed: %w", folder, err)
	}
	return nil
}
