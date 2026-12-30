package git

import (
	"bytes"
	"cmp"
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

	"github.com/PLACEHOLDER/muxon/harness/internal/checkpoint"
)

// Changes are the files of a folder that are not as they are in the last commit.
type Changes struct {
	// Files are sorted by path. A file that was taken out of git but not deleted is in
	// it twice, as deleted and as untracked.
	Files []checkpoint.Change
	// Incomplete says why files may be missing. It is empty when none are.
	Incomplete string
	// Repository is the top folder of the repository.
	Repository string
	// Part is set when the folder is not the whole repository. Changes in the rest of it
	// are not in Files.
	Part bool
	// NoCommits is set in a repository without a commit, where every file is new.
	NoCommits bool

	folder string
	// base is the last commit, or the empty tree when there is none.
	base string
}

// diffOptions make git diff ignore what the user or the repository set for it.
var diffOptions = []string{"--no-ext-diff", "--no-textconv", "--no-color", "--submodule=short", "--relative", "--find-renames"}

// Uncommitted compares folder with the last commit of its repository. Staged and
// unstaged changes are taken together, and untracked files are included, except those
// that git ignores and muxon's own records in .muxon.
func Uncommitted(ctx context.Context, folder string) (Changes, error) {
	if !inRepository(folder) {
		return Changes{}, ErrNoRepository
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	found := Changes{folder: folder}
	if err := found.locate(ctx); err != nil {
		return Changes{}, err
	}
	if err := found.compare(ctx); err != nil {
		return Changes{}, err
	}
	if err := found.addConflicts(ctx); err != nil {
		return Changes{}, err
	}
	if err := found.addUntracked(ctx); err != nil {
		return Changes{}, err
	}
	slices.SortStableFunc(found.Files, func(a, b checkpoint.Change) int { return cmp.Compare(a.Path, b.Path) })
	return found, nil
}

// locate finds the top of the repository and the last commit.
func (c *Changes) locate(ctx context.Context) error {
	out, _, err := run(ctx, c.folder, "", "rev-parse", "--show-prefix")
	if err != nil {
		return err
	}
	if c.Repository, err = filepath.EvalSymlinks(c.folder); err != nil {
		return err
	}
	prefix := strings.TrimSuffix(string(out), "\n")
	c.Part = prefix != ""
	for range strings.Count(prefix, "/") {
		c.Repository = filepath.Dir(c.Repository)
	}
	out, _, err = run(ctx, c.folder, "", "rev-parse", "--quiet", "--verify", "HEAD")
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		c.NoCommits = true
		out, _, err = run(ctx, c.folder, "", "hash-object", "-t", "tree", "--stdin")
	}
	c.base = strings.TrimSpace(string(out))
	return err
}

// compare lists what git diff finds. When only the time of a file changed, git diff finds
// that out by itself if it may write the index, so it gets a copy.
func (c *Changes) compare(ctx context.Context) error {
	out, _, err := run(ctx, c.folder, "", "rev-parse", "--git-path", "index")
	if err != nil {
		return err
	}
	original := filepath.FromSlash(strings.TrimSuffix(string(out), "\n"))
	if !filepath.IsAbs(original) {
		original = filepath.Join(c.folder, original)
	}
	dir, err := os.MkdirTemp("", "muxon-index-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	index := filepath.Join(dir, "index")
	if err := checkpoint.CopyIndex(original, index); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	args := slices.Concat([]string{"-c", "diff.autoRefreshIndex=true", "diff"}, diffOptions, []string{"--raw", "--numstat", "-z", c.base, "--"})
	if out, _, err = run(ctx, c.folder, index, args...); err != nil {
		return err
	}
	c.Files, err = checkpoint.ParseDiff(out)
	return err
}

// addConflicts marks the files with a merge conflict. The version of the last commit
// may have been left in place, and then git diff does not list the file.
func (c *Changes) addConflicts(ctx context.Context) error {
	out, _, err := run(ctx, c.folder, "", "ls-files", "--unmerged", "-z")
	if err != nil {
		return err
	}
	last := ""
	for entry := range strings.SplitSeq(string(out), "\x00") {
		_, path, ok := strings.Cut(entry, "\t")
		if !ok || path == last {
			continue
		}
		last = path
		i := slices.IndexFunc(c.Files, func(file checkpoint.Change) bool { return file.Path == path })
		if i < 0 {
			c.Files = append(c.Files, checkpoint.Change{Path: path, Kind: checkpoint.Conflicted})
			continue
		}
		c.Files[i].Kind = checkpoint.Conflicted
	}
	return nil
}

func (c *Changes) addUntracked(ctx context.Context) error {
	out, warnings, err := run(ctx, c.folder, "", "ls-files", "--others", "--exclude-standard", "--exclude=.muxon/", "-z")
	if err != nil {
		return err
	}
	c.Incomplete = warnings
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name == "" {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		file := checkpoint.Change{Path: strings.TrimSuffix(name, "/"), Kind: checkpoint.Untracked}
		if file.Path != name {
			file.Repository = true
			c.Files = append(c.Files, file)
			continue
		}
		text, err := c.read(name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		file.Added = countLines(text)
		file.Binary, file.Large = errors.Is(err, checkpoint.ErrBinary), errors.Is(err, checkpoint.ErrTooLarge)
		c.Files = append(c.Files, file)
	}
	return nil
}

// read returns the text of a file, or the target of a symbolic link. It does not follow
// links, which can lead out of the project.
func (c *Changes) read(name string) (string, error) {
	path := filepath.Join(c.folder, filepath.FromSlash(name))
	info, err := os.Lstat(path)
	switch {
	case err != nil:
		return "", err
	case info.Mode()&fs.ModeSymlink != 0:
		return os.Readlink(path)
	case !info.Mode().IsRegular():
		return "", checkpoint.ErrBinary
	case info.Size() > checkpoint.MaxVersion:
		return "", checkpoint.ErrTooLarge
	}
	b, err := os.ReadFile(path) //nolint:gosec // G304: git lists the file in the project
	if err != nil {
		return "", err
	}
	if bytes.IndexByte(b, 0) >= 0 {
		return "", checkpoint.ErrBinary
	}
	return string(b), nil
}

func countLines(text string) int {
	count := strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		count++
	}
	return count
}

// Patch returns the change of one of c.Files as a unified diff with that many unchanged
// lines around each difference. It is empty when only the name or the mode of the file
// changed. The errors of [checkpoint.Store.Patch] say why there is none.
func (c Changes) Patch(ctx context.Context, file checkpoint.Change, around int) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	switch {
	case file.Kind == checkpoint.Untracked && file.Repository:
		return "", checkpoint.ErrRepository
	case file.Kind == checkpoint.Untracked:
		text, err := c.read(file.Path)
		return newFile(text), err
	case file.Binary:
		return "", checkpoint.ErrBinary
	}
	paths := []string{file.Path}
	if file.From != "" {
		paths = []string{file.From, file.Path}
	}
	if !file.Repository {
		if err := c.checkSize(ctx, paths); err != nil {
			return "", err
		}
	}
	args := slices.Concat([]string{"-c", "diff.autoRefreshIndex=false", "diff"}, diffOptions, []string{"--unified=" + strconv.Itoa(around), c.base, "--"}, paths)
	out, _, err := run(ctx, c.folder, "", args...)
	if err != nil || !bytes.Contains(out, []byte("\n@@ ")) {
		return "", err
	}
	return string(out), nil
}

// checkSize returns [checkpoint.ErrTooLarge] if a version of the file is too large.
func (c Changes) checkSize(ctx context.Context, paths []string) error {
	if info, err := os.Lstat(filepath.Join(c.folder, filepath.FromSlash(paths[len(paths)-1]))); err == nil && info.Size() > checkpoint.MaxVersion {
		return checkpoint.ErrTooLarge
	}
	out, _, err := run(ctx, c.folder, "", "ls-tree", "-l", "-z", c.base, "--", paths[0])
	if err != nil {
		return err
	}
	meta, _, _ := strings.Cut(string(out), "\t")
	fields := strings.Fields(meta)
	if len(fields) != 4 {
		return nil
	}
	if size, err := strconv.Atoi(fields[3]); err == nil && size > checkpoint.MaxVersion {
		return checkpoint.ErrTooLarge
	}
	return nil
}

// newFile writes text as a unified diff that adds every line of it.
func newFile(text string) string {
	if text == "" {
		return ""
	}
	var out strings.Builder
	fmt.Fprintf(&out, "@@ -0,0 +1,%d @@\n", countLines(text))
	for line := range strings.Lines(text) {
		out.WriteString("+" + line)
	}
	if !strings.HasSuffix(text, "\n") {
		out.WriteString("\n\\ No newline at end of file\n")
	}
	return out.String()
}
