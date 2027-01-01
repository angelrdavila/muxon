package checkpoint

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/mockup"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const (
	snapshotTimeout = time.Minute
	pruneAge        = "14.days.ago"

	// startRefs names the trees of the sessions' starts, by the hex of
	// the session ID, because a ref can't have every character.
	startRefs = "refs/muxon/start/"

	// addedSome is git add's exit code when it skipped files that it can't read.
	addedSome = 1

	// exactBytes keeps git from converting line endings or running filters. This
	// file has priority over the project's own .gitattributes.
	exactBytes = "* -text -eol -filter -ident -working-tree-encoding\n"
)

// shadow snapshots the whole workspace into a git repository of its own, apart
// from the user's. It also works in a folder that is not a git repository. Files
// that .gitignore excludes are left out, except for the mock-ups.
type shadow struct {
	root  string
	dir   string
	index string
	tree  string
	// off is set after a failure, so that a workspace that can't be saved doesn't
	// delay every command.
	off bool
}

// SkipSnapshots is only for tests. It leaves out the snapshots of the whole workspace,
// which start git several times in each session. Edits can still be undone.
var SkipSnapshots bool

// ShadowDir returns the git directory that holds the workspace snapshots.
func ShadowDir(root string) string {
	return filepath.Join(root, ".muxon", "shadow", "git")
}

// Prune removes workspace snapshots that are older than 14 days, except those from
// the start of sessions that still exist.
func Prune(ctx context.Context, root string) error {
	s := newShadow(root, "")
	if _, err := os.Stat(s.dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	refs, err := s.git(ctx, nil, "for-each-ref", "--format=%(refname)", startRefs)
	if err != nil {
		return err
	}
	for _, ref := range strings.Fields(string(refs)) {
		if id, err := hex.DecodeString(strings.TrimPrefix(ref, startRefs)); err == nil {
			if _, err := os.Stat(filepath.Join(root, ".muxon", "sessions", string(id))); !errors.Is(err, fs.ErrNotExist) {
				continue
			}
		}
		if _, err := s.git(ctx, nil, "update-ref", "-d", ref); err != nil {
			return err
		}
	}
	_, err = s.git(ctx, nil, "prune", "--expire="+pruneAge)
	return err
}

func newShadow(root, index string) *shadow {
	return &shadow{root: root, dir: ShadowDir(root), index: index}
}

func (s *shadow) snapshot(ctx context.Context) {
	s.tree = ""
	if s.off || SkipSnapshots {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	tree, err := s.fullTree(ctx)
	if err != nil {
		s.off = true
		slog.Warn("could not save the workspace before a command; /undo can't revert its changes", "err", err)
		return
	}
	s.tree = tree
}

// fullTree saves every file and returns the tree.
func (s *shadow) fullTree(ctx context.Context) (string, error) {
	s.seedIndex()
	tree, err := s.writeTree(ctx)
	if err != nil && ctx.Err() == nil {
		// The index can name objects that muxon gc has removed.
		_ = os.Remove(s.index)
		tree, err = s.writeTree(ctx)
	}
	if err == nil {
		s.shareIndex()
	}
	return tree, err
}

// seedIndex starts a new index from the last one of any session. Git then reads
// only the files that changed since. Without it, git reads all of them.
func (s *shadow) seedIndex() {
	if _, err := os.Stat(s.index); errors.Is(err, fs.ErrNotExist) {
		_ = os.MkdirAll(filepath.Dir(s.index), 0o700)
		_ = CopyIndex(s.lastIndex(), s.index)
	}
}

func (s *shadow) shareIndex() {
	tmp := s.index + ".share"
	if err := CopyIndex(s.index, tmp); err == nil {
		err = os.Rename(tmp, s.lastIndex())
	}
	_ = os.Remove(tmp)
}

func (s *shadow) lastIndex() string { return filepath.Join(s.dir, "muxon-last-index") }

// CopyIndex copies a git index with its time. Git compares that time with those of
// the files, to find files that changed right after they were added.
func CopyIndex(src, dest string) error {
	info, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := copyFile(src, dest); err != nil {
		return err
	}
	return os.Chtimes(dest, info.ModTime(), info.ModTime())
}

func (s *shadow) writeTree(ctx context.Context) (string, error) {
	if err := s.init(ctx); err != nil {
		return "", err
	}
	// A git that was stopped leaves its lock. Only this session uses the index.
	if err := os.Remove(s.index + ".lock"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := s.add(ctx, "."); err != nil {
		return "", err
	}
	if _, err := OwnFolder(s.root, path.Base(mockup.Dir)); err == nil {
		if err := s.add(ctx, "-f", mockup.Dir, ":(exclude)"+mockup.IgnoreFile); err != nil {
			return "", err
		}
	}
	out, err := s.git(ctx, nil, "write-tree")
	return strings.TrimSpace(string(out)), err
}

// add puts files into the index. An option can come before the paths.
func (s *shadow) add(ctx context.Context, args ...string) error {
	_, err := s.git(ctx, nil, append([]string{"add", "-A", "--ignore-errors"}, args...)...)
	if err == nil {
		return nil
	}
	// On Windows a git that was stopped also exits with 1.
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != addedSome {
		return err
	}
	slog.Warn("some files are not in the snapshot, so /undo can't restore them after a command", "err", err)
	return nil
}

func (s *shadow) init(ctx context.Context) error {
	if err := makePrivate(filepath.Dir(s.index)); err != nil {
		return err
	}
	attributes := filepath.Join(s.dir, "info", "attributes")
	if _, err := os.Stat(attributes); err == nil {
		return nil
	}
	if err := errors.Join(makePrivate(filepath.Dir(s.dir)), os.MkdirAll(s.dir, 0o700)); err != nil {
		return err
	}
	if _, err := s.git(ctx, nil, "init", "-q"); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(attributes), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(s.dir, "info", "exclude"), []byte("/.muxon/\n"), 0o600); err != nil {
		return err
	}
	return os.WriteFile(attributes, []byte(exactBytes), 0o600)
}

// restoreTo writes the snapshot's version of paths to the files that dest names,
// and returns their states. Paths that the snapshot lacks are left out.
func (s *shadow) restoreTo(ctx context.Context, paths []string, dest func(i int) (name, path string)) map[string]state {
	saved := make(map[string]state)
	if s.tree == "" || len(paths) == 0 {
		return saved
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), snapshotTimeout)
	defer cancel()
	if err := s.extract(ctx, paths, dest, saved); err != nil {
		slog.Warn("could not read the workspace snapshot", "err", err)
	}
	return saved
}

type treeFile struct {
	path, mode, object string
}

func (s *shadow) extract(ctx context.Context, paths []string, dest func(i int) (name, path string), saved map[string]state) error {
	listing, err := s.git(ctx, nil, "ls-tree", "-r", "-z", s.tree)
	if err != nil {
		return err
	}
	inTree := make(map[string]treeFile)
	for _, line := range strings.Split(string(listing), "\x00") {
		meta, path, ok := strings.Cut(line, "\t")
		fields := strings.Fields(meta)
		if ok && len(fields) == 3 && fields[1] == "blob" {
			inTree[path] = treeFile{path: path, mode: fields[0], object: fields[2]}
		}
	}
	var files []treeFile
	var request bytes.Buffer
	for _, p := range paths {
		if f, ok := inTree[p]; ok {
			files = append(files, f)
			request.WriteString(f.object + "\n")
		}
	}
	if len(files) == 0 {
		return nil
	}
	out, err := s.git(ctx, &request, "cat-file", "--batch")
	if err != nil {
		return err
	}
	r := bufio.NewReader(bytes.NewReader(out))
	for i, f := range files {
		content, err := nextObject(r)
		if err != nil {
			return fmt.Errorf("read %s: %w", f.path, err)
		}
		if f.mode == "120000" {
			saved[f.path] = state{Kind: kindSymlink, Link: string(content)}
			continue
		}
		name, path := dest(i)
		if err := os.WriteFile(path, content, 0o600); err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		mode := os.FileMode(0o644)
		if f.mode == "100755" {
			mode = 0o755
		}
		saved[f.path] = state{Kind: kindFile, Mode: mode, Hash: hex.EncodeToString(sum[:]), Blob: name}
	}
	return nil
}

// nextObject reads one "<object> <type> <size>" header and its content.
func nextObject(r *bufio.Reader) ([]byte, error) {
	header, err := r.ReadString('\n')
	if err != nil {
		return nil, err
	}
	fields := strings.Fields(header)
	if len(fields) != 3 {
		return nil, fmt.Errorf("unexpected object header %q", strings.TrimSpace(header))
	}
	size, err := strconv.Atoi(fields[2])
	if err != nil {
		return nil, err
	}
	content := make([]byte, size+1)
	if _, err := io.ReadFull(r, content); err != nil {
		return nil, err
	}
	return content[:size], nil
}

func (s *shadow) git(ctx context.Context, stdin io.Reader, args ...string) ([]byte, error) {
	settings := []string{"-c", "core.longpaths=true", "-c", "core.fsync=none", "-c", "core.safecrlf=false", "-c", "core.bare=false", "-c", "core.fsmonitor=false"}
	cmd := subproc.Command(ctx, "git", append(settings, args...)...)
	cmd.Dir = s.root
	cmd.Env = append(subproc.WithoutGit(os.Environ()), "GIT_DIR="+s.dir, "GIT_WORK_TREE="+s.root, "GIT_INDEX_FILE="+s.index, "GIT_OPTIONAL_LOCKS=0")
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}
