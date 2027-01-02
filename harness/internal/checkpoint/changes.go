package checkpoint

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/atomicfile"
)

const (
	startFile = "start.json"

	// MaxVersion is the size of the largest file version that a patch is made of.
	MaxVersion = 1 << 20
)

// ErrTooLarge is returned by [Store.Patch] for a file that is too large to show.
var ErrTooLarge = errors.New("the file is too large to show")

// ErrBinary is returned by [Store.Patch] for a file that is not text.
var ErrBinary = errors.New("the file is not text")

// ErrRepository is returned by [Store.Patch] for a repository inside the project.
var ErrRepository = errors.New("the folder is a git repository of its own")

// ChangeKind says what happened to a file.
type ChangeKind string

// What can happen to a file. Only a comparison with the last commit has untracked
// files, which git does not know yet, and files with a merge conflict.
const (
	Added      ChangeKind = "added"
	Modified   ChangeKind = "modified"
	Deleted    ChangeKind = "deleted"
	Renamed    ChangeKind = "renamed"
	Untracked  ChangeKind = "untracked"
	Conflicted ChangeKind = "conflict"
)

// Change is a file that is not as it was when the session started, or in the last
// commit.
type Change struct {
	Path string
	// From is the earlier path of a renamed file.
	From string
	Kind ChangeKind
	// Added and Removed count lines. They are 0 when one of the fields below is set.
	Added, Removed int
	// Binary is set for a file that is not text.
	Binary bool
	// Large is set for a file that was too large to count its lines.
	Large bool
	// Repository is set for a folder that is a git repository of its own, such as a
	// submodule. Its files are not compared.
	Repository bool

	before, after version
}

// version is where the content of a file is: an object of the snapshot
// repository, or a file.
type version struct{ object, file string }

// Changes are the files that changed since the session started, sorted by path. It
// does not matter who changed them.
type Changes struct {
	Files []Change
	// Incomplete says why files may be missing. It is empty when none are.
	Incomplete string
}

type start struct {
	Tree  string `json:"tree,omitempty"`
	Error string `json:"error,omitempty"`
}

// Start saves the workspace as it is before the first goal of the session. Later
// calls do nothing, also after a failure, because by then the session may have
// changed files.
func (s *Store) Start(ctx context.Context) error {
	if SkipSnapshots {
		return nil
	}
	path := filepath.Join(filepath.Dir(s.dir), startFile)
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	var begin start
	err := makePrivate(filepath.Dir(s.dir))
	if err == nil {
		ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
		defer cancel()
		begin.Tree, err = s.shadow.fullTree(ctx)
		if err == nil {
			_, err = s.shadow.git(ctx, nil, "update-ref", s.startRef(), begin.Tree)
		}
	}
	if err != nil {
		begin = start{Error: err.Error()}
	}
	b, marshalErr := json.Marshal(begin)
	if marshalErr != nil {
		return errors.Join(err, marshalErr)
	}
	return errors.Join(err, atomicfile.Write(path, b, 0o600))
}

// startRef keeps git from pruning the snapshot while the session exists.
func (s *Store) startRef() string {
	return startRefs + hex.EncodeToString([]byte(filepath.Base(filepath.Dir(filepath.Dir(s.dir)))))
}

// Changes compares the workspace with [Store.Start]. Files that git ignores are only
// in the result when an undo checkpoint has them.
func (s *Store) Changes(ctx context.Context) (Changes, error) {
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	var out Changes
	edits, dropped, err := s.edits()
	if err != nil {
		return out, err
	}
	b, err := os.ReadFile(filepath.Join(filepath.Dir(s.dir), startFile))
	if errors.Is(err, fs.ErrNotExist) && len(edits) == 0 {
		return out, nil
	}
	var begin start
	if err == nil {
		err = json.Unmarshal(b, &begin)
	}
	if err == nil && begin.Tree == "" {
		err = errors.New(cmp.Or(begin.Error, "no snapshot"))
	}
	var now string
	if err == nil {
		// The index of the store may be in use by a running goal.
		seen := newShadow(s.root, filepath.Join(filepath.Dir(s.dir), "changes-index"))
		if now, err = seen.fullTree(ctx); err == nil {
			out.Files, err = seen.compare(ctx, begin.Tree, now)
		}
	}
	if err != nil {
		if ctx.Err() != nil {
			return Changes{}, ctx.Err()
		}
		out = Changes{Files: edits, Incomplete: "the project could not be compared with its state at the start (" + err.Error() + "), so these are only the changes that undo knows"}
		if dropped {
			out.Incomplete += ", without the oldest ones"
		}
		return out, nil
	}
	ignored, err := s.missingFrom(ctx, now, edits, out.Files)
	if err != nil {
		return Changes{}, err
	}
	out.Files = append(out.Files, ignored...)
	slices.SortFunc(out.Files, func(a, b Change) int { return cmp.Compare(a.Path, b.Path) })
	return out, nil
}

// edits returns the files that differ from their oldest checkpoint. The second
// result says that there were older checkpoints.
func (s *Store) edits() ([]Change, bool, error) {
	numbers, err := s.numbers()
	if err != nil {
		return nil, false, err
	}
	seen := map[string]bool{}
	var out []Change
	for _, n := range numbers {
		rec, err := s.read(n)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, false, err
		}
		for _, e := range rec.Entries {
			if seen[e.Path] {
				continue
			}
			seen[e.Path] = true
			now := s.look(e.Path)
			hadFile, hasFile := e.Before.Kind == kindFile, now.Kind == kindFile
			if now.same(e.Before) || !hadFile && !hasFile {
				continue
			}
			change := Change{Path: e.Path, Kind: Modified}
			if hadFile {
				change.before.file = filepath.Join(rec.dir, e.Before.Blob)
			} else {
				change.Kind = Added
			}
			if hasFile {
				change.after.file, err = s.resolve(e.Path)
			} else {
				change.Kind = Deleted
			}
			if err != nil {
				return nil, false, err
			}
			change.count()
			out = append(out, change)
		}
	}
	slices.SortFunc(out, func(a, b Change) int { return cmp.Compare(a.Path, b.Path) })
	return out, len(numbers) > 0 && numbers[0] > 1, nil
}

// missingFrom returns the edits that the snapshot can't show, because git ignores
// those files.
func (s *Store) missingFrom(ctx context.Context, tree string, edits, found []Change) ([]Change, error) {
	left := slices.DeleteFunc(slices.Clone(edits), func(e Change) bool {
		return slices.ContainsFunc(found, func(c Change) bool { return c.Path == e.Path || c.From == e.Path })
	})
	if len(left) == 0 {
		return nil, nil
	}
	listing, err := s.shadow.git(ctx, nil, "ls-tree", "-r", "-z", "--name-only", tree)
	if err != nil {
		return nil, err
	}
	inTree := map[string]bool{}
	for _, name := range strings.Split(string(listing), "\x00") {
		inTree[name] = true
	}
	return slices.DeleteFunc(left, func(c Change) bool { return inTree[c.Path] }), nil
}

// count fills in the line counts of a change that git did not compare.
func (c *Change) count() {
	before, errBefore := readVersion(c.before.file)
	after, errAfter := readVersion(c.after.file)
	if err := errors.Join(errBefore, errAfter); err != nil {
		c.Binary, c.Large = errors.Is(err, ErrBinary), errors.Is(err, ErrTooLarge)
		return
	}
	c.Added, c.Removed = lineDelta(before, after)
}

// lineDelta counts the lines that only one of the texts has, wherever they are.
func lineDelta(before, after string) (added, removed int) {
	count := map[string]int{}
	for line := range strings.Lines(after) {
		count[line]++
	}
	for line := range strings.Lines(before) {
		count[line]--
	}
	for _, n := range count {
		added += max(n, 0)
		removed += max(-n, 0)
	}
	return added, removed
}

func readVersion(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if info.Size() > MaxVersion {
		return "", ErrTooLarge
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return "", ErrBinary
	}
	return string(b), nil
}

// Patch returns the change of a file, as [Store.Changes] found it, as a unified diff
// with that many unchanged lines around each difference. It is empty when only the
// name or the mode of the file changed.
func (s *Store) Patch(ctx context.Context, c Change, context int) (string, error) {
	switch {
	case c.Repository:
		return "", ErrRepository
	case c.Binary:
		return "", ErrBinary
	}
	before, err := s.object(ctx, c.before)
	if err != nil {
		return "", err
	}
	after, err := s.object(ctx, c.after)
	if err != nil || before == after {
		return "", err
	}
	out, err := s.shadow.git(ctx, nil, "diff", "--no-ext-diff", "--no-textconv", "--no-color", "--text", "-U"+strconv.Itoa(context), before, after)
	return string(out), err
}

// object returns the name of an object of the snapshot repository that holds v.
func (s *Store) object(ctx context.Context, v version) (string, error) {
	if v.object == "" {
		text, err := readVersion(v.file)
		if err != nil {
			return "", err
		}
		name, err := s.shadow.git(ctx, strings.NewReader(text), "hash-object", "-w", "--stdin")
		return strings.TrimSpace(string(name)), err
	}
	size, err := s.shadow.git(ctx, nil, "cat-file", "-s", v.object)
	if err != nil {
		return "", err
	}
	if n, err := strconv.Atoi(strings.TrimSpace(string(size))); err != nil || n > MaxVersion {
		return "", errors.Join(ErrTooLarge, err)
	}
	return v.object, nil
}

// compare lists the files that differ between two trees.
func (s *shadow) compare(ctx context.Context, from, to string) ([]Change, error) {
	out, err := s.git(ctx, nil, "diff-tree", "-r", "-z", "-M", "--raw", "--numstat", from, to)
	if err != nil {
		return nil, err
	}
	return ParseDiff(out)
}

// ParseDiff reads what git diff writes with --raw, --numstat and -z.
func ParseDiff(out []byte) ([]Change, error) {
	r := bufio.NewReader(bytes.NewReader(out))
	next := func() string {
		text, _ := r.ReadString(0)
		return strings.TrimSuffix(text, "\x00")
	}
	var changes []Change
	for {
		head := next()
		if head == "" {
			return changes, nil
		}
		if meta, ok := strings.CutPrefix(head, ":"); ok {
			change, err := rawChange(meta, next)
			if err != nil {
				return nil, err
			}
			changes = append(changes, change)
			continue
		}
		fields := strings.SplitN(head, "\t", 3)
		if len(fields) != 3 {
			return nil, fmt.Errorf("unexpected line counts %q", head)
		}
		path := fields[2]
		if path == "" {
			next()
			path = next()
		}
		i := slices.IndexFunc(changes, func(c Change) bool { return c.Path == path })
		if i < 0 {
			return nil, fmt.Errorf("line counts of an unknown file %q", path)
		}
		added, errAdded := strconv.Atoi(fields[0])
		removed, errRemoved := strconv.Atoi(fields[1])
		changes[i].Added, changes[i].Removed = added, removed
		changes[i].Binary = changes[i].Binary || errAdded != nil || errRemoved != nil
	}
}

// rawChange reads "<mode> <mode> <object> <object> <status>" and the paths after it.
func rawChange(meta string, next func() string) (Change, error) {
	const folderInRepo = "160000"
	fields := strings.Fields(meta)
	if len(fields) != 5 {
		return Change{}, fmt.Errorf("unexpected change %q", meta)
	}
	change := Change{Path: next(), Kind: Modified, before: version{object: fields[2]}, after: version{object: fields[3]}}
	switch fields[4][0] {
	case 'A':
		change.Kind, change.before = Added, version{}
	case 'D':
		change.Kind, change.after = Deleted, version{}
	case 'R':
		change.Kind, change.From, change.Path = Renamed, change.Path, next()
	}
	change.Repository = fields[0] == folderInRepo || fields[1] == folderInRepo
	return change, nil
}
