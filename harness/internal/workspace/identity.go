package workspace

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// Identity says which files a check ran on.
type Identity struct {
	// Repository is the origin remote without credentials, or the folder name.
	Repository string
	// BaseCommit is HEAD, or empty before the first commit.
	BaseCommit string
	// Tree is the git tree of the files as they are now, committed or not. A
	// commit of all of them has the same tree.
	Tree string
}

// Identify describes the files in root. Outside a git repository it returns
// only the folder name. It leaves the user's index alone.
func Identify(ctx context.Context, root string) (Identity, error) {
	id := Identity{Repository: filepath.Base(root)}
	top, err := git(ctx, root, nil, "rev-parse", "--show-toplevel")
	if err != nil {
		return id, nil
	}
	id.Repository = filepath.Base(top)
	if remote, err := git(ctx, root, nil, "remote", "get-url", "origin"); err == nil && remote != "" {
		id.Repository = withoutLogin(remote)
	}
	if head, err := git(ctx, root, nil, "rev-parse", "--verify", "HEAD"); err == nil {
		id.BaseCommit = head
	}
	id.Tree, err = currentTree(ctx, top)
	return id, err
}

// currentTree stages every file in a copy of the index. Starting from the copy
// keeps tracked files that .gitignore would skip, as a commit does.
func currentTree(ctx context.Context, top string) (string, error) {
	index, err := git(ctx, top, nil, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", err
	}
	dir, err := os.MkdirTemp("", "muxon-index-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(dir)
	tmp := filepath.Join(dir, "index")
	if err := copyIndex(tmp, index); err != nil && !os.IsNotExist(err) {
		return "", err
	}
	env := []string{"GIT_INDEX_FILE=" + tmp}
	if _, err := git(ctx, top, env, "add", "-A", "--", ".", ":(exclude,glob)**/.muxon/**"); err != nil {
		return "", err
	}
	return git(ctx, top, env, "write-tree")
}

// copyIndex copies a git index with its time. Git compares that time with those of
// the files, to find files that changed right after they were added.
func copyIndex(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Close(); err != nil {
		return err
	}
	return os.Chtimes(dst, info.ModTime(), info.ModTime())
}

func git(ctx context.Context, dir string, env []string, args ...string) (string, error) {
	cmd := subproc.Command(ctx, "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return strings.TrimSpace(string(out)), nil
}

// withoutLogin removes a user name and password or token from a remote URL.
func withoutLogin(remote string) string {
	u, err := url.Parse(remote)
	if err != nil || u.Host == "" {
		return remote
	}
	u.User = nil
	u.RawQuery = ""
	return u.String()
}
