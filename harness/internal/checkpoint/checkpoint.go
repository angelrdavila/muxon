// Package checkpoint saves files before a session changes them, so that the
// change can be undone. One checkpoint covers one batch of tool calls.
package checkpoint

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/atomicfile"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

const (
	// keep is how many checkpoints a session holds.
	keep = 20

	recordFile = "checkpoint.json"
)

// ErrNone means that the session has nothing to undo.
var ErrNone = errors.New("nothing to undo")

// ChangedError reports files that something other than the session changed after
// the checkpoint. Undoing would lose those changes.
type ChangedError struct {
	Files []string
}

func (e *ChangedError) Error() string {
	return "changed since muxon edited them, so nothing was undone: " + strings.Join(e.Files, ", ")
}

// Store holds the checkpoints of one session. It is not safe for concurrent use.
type Store struct {
	root    string
	dir     string
	shadow  *shadow
	current *record
	// touched are the entries that the running tool call may change.
	touched []string
}

// record is the stored form of one checkpoint.
type record struct {
	Entries []*entry `json:"entries"`
	// Unsaved are changed files of which there is no earlier copy.
	Unsaved []string `json:"unsaved,omitempty"`

	number int
	dir    string
}

type entry struct {
	Path   string `json:"path"`
	Before state  `json:"before"`
	// After is what the session left behind. It is nil until the tool call ends.
	After *state `json:"after,omitempty"`
}

// New returns the store of a session. Checkpoints of earlier runs of the same
// session stay available.
func New(root, sessionID string) *Store {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	session := filepath.Join(root, ".muxon", "sessions", sessionID, "snapshots")
	return &Store{
		root:   root,
		dir:    filepath.Join(session, "cp"),
		shadow: newShadow(root, filepath.Join(session, "index")),
	}
}

// Begin ends the current batch. The next saved file starts a new checkpoint.
func (s *Store) Begin() {
	s.current = nil
	s.touched = nil
}

// Save copies paths as they are now. Call it before changing them. A folder is
// saved with everything in it.
func (s *Store) Save(paths ...string) error {
	rec, err := s.open()
	if err != nil {
		return err
	}
	for _, p := range paths {
		if err := s.capture(rec, clean(p)); err != nil {
			return fmt.Errorf("save %s for undo: %w", p, err)
		}
	}
	return rec.write()
}

// SaveMove is Save for a file or folder that is about to move.
func (s *Store) SaveMove(from, to string) error {
	from, to = clean(from), clean(to)
	abs, err := tools.ResolvePath(s.root, from)
	if err != nil {
		return err
	}
	paths := []string{from}
	err = filepath.WalkDir(abs, func(name string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(abs, name)
		if err != nil {
			return err
		}
		paths = append(paths, clean(filepath.Join(to, rel)))
		return nil
	})
	if err != nil {
		return err
	}
	return s.Save(paths...)
}

// Seal records what the finished tool call left behind, which later shows
// whether somebody else changed the files.
func (s *Store) Seal() error {
	if s.current == nil || len(s.touched) == 0 {
		return nil
	}
	for _, p := range s.touched {
		e := s.current.find(p)
		if e == nil {
			continue
		}
		after := s.look(p)
		e.After = &after
	}
	s.touched = nil
	return s.current.write()
}

// BeforeCommand saves the workspace before a command that may change any file.
func (s *Store) BeforeCommand(ctx context.Context) {
	s.shadow.snapshot(ctx)
}

// AfterCommand saves the earlier copies of the files that the command created
// and changed. Deleted files count as changed. listErr says that the caller could
// not tell which files those are.
func (s *Store) AfterCommand(ctx context.Context, created, changed []string, listErr error) error {
	if len(created)+len(changed) == 0 && listErr == nil {
		return nil
	}
	rec, err := s.open()
	if err != nil {
		return err
	}
	if listErr != nil {
		rec.addUnsaved("files changed by a command (the workspace could not be listed)")
	}
	for _, p := range created {
		if rec.find(p) == nil {
			rec.Entries = append(rec.Entries, &entry{Path: p, Before: state{Kind: kindAbsent}})
		}
		s.touch(p)
	}
	var wanted []string
	for _, p := range changed {
		if rec.find(p) == nil {
			wanted = append(wanted, p)
		}
		s.touch(p)
	}
	saved := s.shadow.restoreTo(ctx, wanted, rec.blobPath)
	for _, p := range wanted {
		before, ok := saved[p]
		if !ok {
			rec.addUnsaved(p)
			continue
		}
		if abs, err := s.resolve(p); err == nil {
			if info, err := os.Lstat(abs); err == nil && info.Mode().IsRegular() && before.Kind == kindFile {
				before.Mode = info.Mode().Perm()
			}
		}
		rec.Entries = append(rec.Entries, &entry{Path: p, Before: before})
	}
	if err := rec.write(); err != nil {
		return err
	}
	return s.Seal()
}

// Latest returns the files that Undo would put back.
func (s *Store) Latest() ([]string, error) {
	rec, err := s.newest()
	if err != nil {
		return nil, err
	}
	return rec.files(), nil
}

// NextUndo returns what [Store.Undo] would do if nothing else changes the files. It only
// reads the checkpoint and changes nothing.
func (s *Store) NextUndo() (tools.UndoResult, error) {
	rec, err := s.newest()
	if err != nil {
		return tools.UndoResult{}, err
	}
	return tools.UndoResult{Restored: rec.restorable(rec.Unsaved), Unsaved: slices.Clone(rec.Unsaved)}, nil
}

// Undo puts the files of the newest checkpoint back and removes the checkpoint.
// It changes nothing when somebody else has edited one of the files since. The
// versions that it replaces are kept, because a file that a command seemed to
// create can be one that the user moved in or wrote meanwhile.
func (s *Store) Undo() (tools.UndoResult, error) {
	rec, err := s.newest()
	if err != nil {
		return tools.UndoResult{}, err
	}
	unsaved := slices.Clone(rec.Unsaved)
	var entries []*entry
	var conflicts []string
	for _, e := range rec.Entries {
		now := s.look(e.Path)
		switch {
		case now.same(e.Before):
		case e.After != nil && !now.same(*e.After):
			conflicts = append(conflicts, e.Path)
			continue
		case now.Kind == kindOther || e.Before.Kind == kindOther:
			unsaved = append(unsaved, e.Path)
			continue
		}
		entries = append(entries, e)
	}
	if len(conflicts) > 0 {
		return tools.UndoResult{}, &ChangedError{Files: conflicts}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	kept, err := s.keepCurrent(entries)
	if err != nil {
		return tools.UndoResult{}, err
	}
	if err := s.putBack(rec, entries); err != nil {
		return tools.UndoResult{}, err
	}
	s.Begin()
	if err := os.RemoveAll(rec.dir); err != nil {
		return tools.UndoResult{}, fmt.Errorf("remove used checkpoint: %w", err)
	}
	return tools.UndoResult{Restored: rec.restorable(unsaved), Unsaved: unsaved, Kept: kept}, nil
}

// keepCurrent copies the files that undo is about to replace or remove. It
// returns the folder with the copies, relative to the workspace, or "" when there
// is nothing to keep.
func (s *Store) keepCurrent(entries []*entry) (string, error) {
	dir := ""
	for _, e := range entries {
		now := s.look(e.Path)
		if now.Kind != kindFile || now.same(e.Before) {
			continue
		}
		if dir == "" {
			parent := filepath.Join(filepath.Dir(s.dir), "undone")
			if err := os.MkdirAll(parent, 0o700); err != nil {
				return "", fmt.Errorf("keep undone files: %w", err)
			}
			var err error
			if dir, err = os.MkdirTemp(parent, ""); err != nil {
				return "", fmt.Errorf("keep undone files: %w", err)
			}
		}
		abs, err := s.resolve(e.Path)
		if err != nil {
			return "", err
		}
		dest := filepath.Join(dir, filepath.FromSlash(e.Path))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return "", fmt.Errorf("keep undone files: %w", err)
		}
		if err := copyFile(abs, dest); err != nil {
			return "", fmt.Errorf("keep undone files: %w", err)
		}
	}
	if dir == "" {
		return "", nil
	}
	rel, err := filepath.Rel(s.root, dir)
	return filepath.ToSlash(rel), err
}

// putBack removes what was not there before, children first, and then restores
// the rest, parents first. It looks at each path again before it restores it,
// because two paths that differ only in case can be the same file.
func (s *Store) putBack(rec *record, entries []*entry) error {
	for _, e := range slices.Backward(entries) {
		found := s.look(e.Path)
		if found.Kind == kindAbsent || found.Kind == e.Before.Kind {
			continue
		}
		abs, err := s.resolve(e.Path)
		if err != nil {
			return err
		}
		err = os.Remove(abs)
		folderInUse := found.Kind == kindDir && e.Before.Kind == kindAbsent
		if err != nil && !errors.Is(err, fs.ErrNotExist) && !folderInUse {
			return fmt.Errorf("undo %s: %w", e.Path, err)
		}
	}
	for _, e := range entries {
		if e.Before.Kind == kindAbsent || s.look(e.Path).same(e.Before) {
			continue
		}
		abs, err := s.resolve(e.Path)
		if err != nil {
			return err
		}
		if err := e.Before.restore(abs, rec.dir); err != nil {
			return fmt.Errorf("undo %s: %w", e.Path, err)
		}
	}
	return nil
}

// capture adds path to rec as it is now, unless an earlier call of the same
// batch did.
func (s *Store) capture(rec *record, path string) error {
	abs, err := s.resolve(path)
	if err != nil {
		return err
	}
	if e := rec.findFile(s.root, path, abs); e != nil {
		s.touch(e.Path)
		return nil
	}
	before, err := lookAt(abs)
	if err != nil {
		return err
	}
	switch before.Kind {
	case kindAbsent:
		if parent := clean(filepath.Dir(path)); parent != "." {
			if _, err := os.Lstat(filepath.Dir(abs)); errors.Is(err, fs.ErrNotExist) {
				if err := s.capture(rec, parent); err != nil {
					return err
				}
			}
		}
	case kindFile:
		before.Blob = rec.nextBlob()
		if err := copyFile(abs, filepath.Join(rec.dir, before.Blob)); err != nil {
			return err
		}
	}
	rec.Entries = append(rec.Entries, &entry{Path: path, Before: before})
	s.touch(path)
	if before.Kind != kindDir {
		return nil
	}
	children, err := os.ReadDir(abs)
	if err != nil {
		return err
	}
	for _, child := range children {
		if err := s.capture(rec, clean(filepath.Join(path, child.Name()))); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) touch(path string) {
	if !slices.Contains(s.touched, path) {
		s.touched = append(s.touched, path)
	}
}

// look returns what is at path. A path that can't be read counts as
// [kindOther], so that it doesn't keep the other files from being undone.
func (s *Store) look(path string) state {
	abs, err := s.resolve(path)
	if err != nil {
		return state{Kind: kindOther}
	}
	found, err := lookAt(abs)
	if err != nil {
		return state{Kind: kindOther}
	}
	return found
}

// resolve returns the absolute path of a workspace path. The folder has to be in
// the workspace, but a link there may point anywhere, because links are saved and
// never followed.
func (s *Store) resolve(path string) (string, error) {
	if !filepath.IsLocal(filepath.FromSlash(path)) {
		return "", fmt.Errorf("path escapes workspace: %s", path)
	}
	dir, err := tools.ResolvePath(s.root, filepath.Dir(filepath.FromSlash(path)))
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(path)), nil
}

// open returns the checkpoint of the current batch, creating it when needed.
func (s *Store) open() (*record, error) {
	if s.current != nil {
		return s.current, nil
	}
	numbers, err := s.numbers()
	if err != nil {
		return nil, err
	}
	next := 1
	if n := len(numbers); n > 0 {
		next = numbers[n-1] + 1
	}
	for len(numbers) >= keep {
		if err := os.RemoveAll(s.recordDir(numbers[0])); err != nil {
			return nil, fmt.Errorf("remove old checkpoint: %w", err)
		}
		numbers = numbers[1:]
	}
	if err := makePrivate(filepath.Dir(s.dir)); err != nil {
		return nil, fmt.Errorf("create checkpoint: %w", err)
	}
	rec := &record{number: next, dir: s.recordDir(next)}
	if err := os.MkdirAll(rec.dir, 0o700); err != nil {
		return nil, fmt.Errorf("create checkpoint: %w", err)
	}
	s.current = rec
	return rec, nil
}

// newest reads the newest checkpoint that has something to undo. Failed tool
// calls leave some that have not.
func (s *Store) newest() (*record, error) {
	numbers, err := s.numbers()
	if err != nil {
		return nil, err
	}
	for _, n := range slices.Backward(numbers) {
		rec, err := s.read(n)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if rec.changedNothing() {
			continue
		}
		return rec, nil
	}
	return nil, ErrNone
}

func (s *Store) read(n int) (*record, error) {
	rec := &record{number: n, dir: s.recordDir(n)}
	b, err := os.ReadFile(filepath.Join(rec.dir, recordFile))
	if err == nil {
		err = json.Unmarshal(b, rec)
	}
	if err != nil {
		return nil, fmt.Errorf("read checkpoint %d: %w", n, err)
	}
	return rec, nil
}

// numbers returns the stored checkpoints, oldest first.
func (s *Store) numbers() ([]int, error) {
	dirs, err := os.ReadDir(s.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("list checkpoints: %w", err)
	}
	var numbers []int
	for _, d := range dirs {
		if n, err := strconv.Atoi(d.Name()); err == nil && d.IsDir() {
			numbers = append(numbers, n)
		}
	}
	slices.Sort(numbers)
	return numbers, nil
}

func (s *Store) recordDir(n int) string {
	return filepath.Join(s.dir, strconv.Itoa(n))
}

func (r *record) find(path string) *entry {
	for _, e := range r.Entries {
		if e.Path == path {
			return e
		}
	}
	return nil
}

// findFile is find for a path that may be spelled differently, as in "A.txt" and
// "a.txt" on a file system that ignores case.
func (r *record) findFile(root, path, abs string) *entry {
	if e := r.find(path); e != nil {
		return e
	}
	for _, e := range r.Entries {
		if !strings.EqualFold(e.Path, path) {
			continue
		}
		a, errA := os.Lstat(abs)
		b, errB := os.Lstat(filepath.Join(root, filepath.FromSlash(e.Path)))
		if errA == nil && errB == nil && os.SameFile(a, b) {
			return e
		}
	}
	return nil
}

func (r *record) addUnsaved(name string) {
	if !slices.Contains(r.Unsaved, name) {
		r.Unsaved = append(r.Unsaved, name)
	}
}

func (e *entry) unchanged() bool {
	return e.After != nil && e.After.same(e.Before)
}

func (r *record) changedNothing() bool {
	return len(r.Unsaved) == 0 && !slices.ContainsFunc(r.Entries, func(e *entry) bool { return !e.unchanged() })
}

// files returns the changed files. Folders are only named when no file changed.
func (r *record) files() []string {
	var files, folders []string
	for _, e := range r.Entries {
		switch {
		case e.unchanged():
		case e.Before.Kind == kindDir, e.Before.Kind == kindAbsent && e.After != nil && e.After.Kind == kindDir:
			folders = append(folders, e.Path)
		default:
			files = append(files, e.Path)
		}
	}
	if len(files) == 0 {
		files = folders
	}
	sort.Strings(files)
	return files
}

// restorable returns the changed files without the unsaved ones.
func (r *record) restorable(unsaved []string) []string {
	return slices.DeleteFunc(r.files(), func(p string) bool { return slices.Contains(unsaved, p) })
}

func (r *record) nextBlob() string {
	return strconv.Itoa(len(r.Entries)) + ".blob"
}

func (r *record) blobPath(i int) (name, path string) {
	name = strconv.Itoa(len(r.Entries)+i) + ".blob"
	return name, filepath.Join(r.dir, name)
}

func (r *record) write() error {
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := atomicfile.Write(filepath.Join(r.dir, recordFile), b, 0o600); err != nil {
		return fmt.Errorf("write checkpoint: %w", err)
	}
	return nil
}

// makePrivate creates a folder that git ignores, so that copies of the user's
// files don't end up in a commit.
func makePrivate(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n"), 0o600)
}

func clean(path string) string {
	return filepath.ToSlash(filepath.Clean(path))
}
