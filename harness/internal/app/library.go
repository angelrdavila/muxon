package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/filelock"
	"github.com/angelrdavila/muxon/harness/internal/incognito"
	"github.com/angelrdavila/muxon/harness/internal/mockup"
)

const (
	// libraryWait bounds how long a goal waits for another program that copies mock-ups of
	// the same project.
	libraryWait = 30 * time.Second
	// keepRemoved is how long a removed mock-up can still be found in muxon's folder.
	keepRemoved = 30 * 24 * time.Hour
	removedTime = "20060102-150405"
)

// library is the folder in which muxon keeps the mock-ups of a project. Git ignores them, so
// without it a mock-up would stay in the worktree of one session. It is laid out like a
// workspace. Each session works on a copy in its own workspace.
type library struct {
	// project is the folder of the project, and root the one of muxon.
	project, root string
}

func libraryOf(project string) (library, error) {
	project = db.ProjectPath(project)
	home, err := incognito.Home(project)
	if err != nil {
		return library{}, err
	}
	if home, err = filepath.Abs(home); err != nil {
		return library{}, err
	}
	sum := sha256.Sum256([]byte(project))
	name := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_' {
			return r
		}
		return '-'
	}, filepath.Base(project))
	return library{project: project, root: filepath.Join(home, "documents", name+"-"+hex.EncodeToString(sum[:4]))}, nil
}

// lock keeps other programs and sessions out of the library.
func (l library) lock(ctx context.Context) (unlock func(), err error) {
	if err := os.MkdirAll(l.root, 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(l.root, ".lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, libraryWait)
	defer cancel()
	if err := filelock.Lock(ctx, file); err != nil {
		return nil, errors.Join(err, file.Close())
	}
	return func() { _ = file.Close() }, nil
}

// syncMockups makes the mock-ups of a workspace and the ones of its project the same. If both
// have changed one, both versions stay.
func syncMockups(ctx context.Context, project, workspace string) error {
	return withLibrary(project, func(l library, database *db.DB) error {
		return l.sync(ctx, database, workspace, true)
	}, workspace)
}

// withLibrary calls fn, unless neither the library nor any of the workspaces has a mock-up.
func withLibrary(project string, fn func(library, *db.DB) error, workspaces ...string) error {
	l, err := libraryOf(project)
	if err != nil {
		return err
	}
	found := false
	for _, root := range append(workspaces, l.root) {
		names, err := mockup.Names(root)
		found = found || err != nil || len(names) > 0
	}
	if !found {
		return nil
	}
	database, err := db.OpenFor(project)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	return fn(l, database)
}

// sync compares each mock-up in the workspace and in the library with how it was when the two
// were last the same, and copies the one that has changed since. It only writes to the
// workspace if write is set, because a goal may be running there.
func (l library) sync(ctx context.Context, database *db.DB, workspace string, write bool) error {
	unlock, err := l.lock(ctx)
	if err != nil {
		return fmt.Errorf("open the mock-ups of %s: %w", l.project, err)
	}
	defer unlock()
	here, err := mockup.Names(workspace)
	if err != nil {
		return err
	}
	kept, err := mockup.Names(l.root)
	if err != nil {
		return err
	}
	names := slices.Compact(slices.Sorted(slices.Values(append(here, kept...))))
	if err := l.mark(ctx, database, workspace, write || len(here) > 0); err != nil {
		return err
	}
	var failed []error
	for i := 0; i < len(names); i++ {
		other, err := l.syncOne(ctx, database, workspace, names[i], write)
		if err != nil {
			failed = append(failed, err)
		}
		if other != "" && !slices.Contains(names, other) {
			names = append(names, other)
		}
	}
	return errors.Join(append(failed, l.record(ctx, database, workspace))...)
}

// mark gives the library and the workspace the same mark. If they do not have it yet, one of
// them was new, or lost all its mock-ups at once, such as those that git removes with the
// ignored files. Then what was the same before no longer counts, because a mock-up that is
// missing was not deleted on purpose.
func (l library) mark(ctx context.Context, database *db.DB, workspace string, here bool) error {
	mark := mockup.Mark(l.root)
	if mark == "" {
		mark = rand.Text()
		if err := mockup.SetMark(l.root, mark); err != nil {
			return err
		}
	}
	if mockup.Mark(workspace) == mark {
		return nil
	}
	if err := database.ForgetMockupCopies(ctx, workspace); err != nil || !here {
		return err
	}
	return mockup.SetMark(workspace, mark)
}

// syncOne is sync for one mock-up. If both versions stay, it returns the new name of the one
// that the library had.
func (l library) syncOne(ctx context.Context, database *db.DB, workspace, name string, write bool) (other string, err error) {
	here, err := mockup.Digest(workspace, name)
	if err != nil {
		return "", err
	}
	kept, err := mockup.Digest(l.root, name)
	if err != nil {
		return "", err
	}
	last, err := database.MockupCopy(ctx, workspace, name)
	if err != nil {
		return "", err
	}
	same := here
	switch {
	case here == kept:
	case here == last || here == "":
		if here == "" && last != "" && kept == last {
			if err := l.remove(ctx, database, name); err != nil {
				return "", err
			}
			break
		}
		if !write {
			return "", nil
		}
		if err := mockup.Copy(l.root, name, workspace, name); err != nil {
			return "", err
		}
		same = kept
	default:
		if kept != "" && kept != last {
			if other, err = l.setAside(name, kept); err != nil {
				return "", err
			}
		}
		if err := mockup.Copy(workspace, name, l.root, name); err != nil {
			return other, err
		}
	}
	return other, database.SetMockupCopy(ctx, workspace, name, same)
}

// setAside copies a mock-up of the library to a free name, unless it has such a copy.
func (l library) setAside(name, digest string) (string, error) {
	ext := path.Ext(name)
	for n := 2; ; n++ {
		other := fmt.Sprintf("%s-%d%s", strings.TrimSuffix(name, ext), n, ext)
		have, err := mockup.Digest(l.root, other)
		switch {
		case err != nil:
			return "", err
		case have == digest:
			return other, nil
		case have == "":
			return other, mockup.Copy(l.root, name, l.root, other)
		}
	}
}

// remove takes a mock-up and its documents out of the library. Its files stay in another
// folder for some time.
func (l library) remove(ctx context.Context, database *db.DB, name string) error {
	removed := filepath.Join(l.root, "removed")
	if err := os.MkdirAll(removed, 0o700); err != nil {
		return err
	}
	l.clean(removed)
	target := filepath.Join(removed, time.Now().UTC().Format(removedTime)+"-"+name)
	if err := os.RemoveAll(target); err != nil {
		return err
	}
	err := os.Rename(filepath.Join(l.root, filepath.FromSlash(mockup.Dir), name), target)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove the mock-up %s: %w", name, err)
	}
	return database.RemoveDocumentsBelow(ctx, l.project, mockup.Dir+"/"+name)
}

// clean deletes what was removed long ago.
func (l library) clean(removed string) {
	entries, err := os.ReadDir(removed)
	if err != nil {
		slog.Warn("could not look for old mock-ups", "err", err)
		return
	}
	for _, entry := range entries {
		if len(entry.Name()) < len(removedTime) {
			continue
		}
		at, err := time.Parse(removedTime, entry.Name()[:len(removedTime)])
		if err != nil || time.Since(at) < keepRemoved {
			continue
		}
		if err := os.RemoveAll(filepath.Join(removed, entry.Name())); err != nil {
			slog.Warn("could not delete an old mock-up", "err", err)
		}
	}
}

// record makes a document of every mock-up in the library that has none.
func (l library) record(ctx context.Context, database *db.DB, workspace string) error {
	names, err := mockup.Names(l.root)
	if err != nil {
		return err
	}
	docs, err := database.Documents(ctx, l.project)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, doc := range docs {
		have[mockup.Name(doc.Path)] = true
	}
	for _, name := range names {
		page := mockup.Page(l.root, name)
		if have[name] || page == "" {
			continue
		}
		doc := db.Document{Project: l.project, Workspace: workspace, Path: page}
		if info, err := os.Stat(filepath.Join(l.root, filepath.FromSlash(page))); err == nil {
			doc.Updated = info.ModTime()
		}
		if _, err := database.KeepDocument(ctx, doc); err != nil {
			return err
		}
	}
	return nil
}
