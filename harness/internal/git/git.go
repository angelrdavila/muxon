// Package git reads the git repository that a project is in. It changes nothing, takes
// no locks and does not use the network.
//
// A repository can name programs in its settings. This package turns off those that
// only watch or display files. Git still runs the filters that a repository sets for
// its files, such as those of Git LFS, because without them the files seem changed.
// Callers must only use it in a folder that the user trusts.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
)

const (
	timeout = time.Minute
	// outputDelay is how long to wait for a filter that keeps running after git ended.
	outputDelay = 5 * time.Second
)

// ErrNoRepository is returned for a folder that is not in a git repository.
var ErrNoRepository = errors.New("the folder is not in a git repository")

// ErrNotInstalled is returned when there is no git program.
var ErrNotInstalled = errors.New("the git program was not found")

// settings replace those of the user and the repository that run programs, write files,
// or change what this package reads.
var settings = []string{
	"--no-pager", "--literal-pathspecs",
	"-c", "core.fsmonitor=false", "-c", "core.hooksPath=/dev/null", "-c", "core.splitIndex=false",
	"-c", "core.longpaths=true", "-c", "core.safecrlf=false", "-c", "diff.suppressBlankEmpty=false",
}

// inRepository reports whether git would find a repository for folder. Git looks for
// the same name in the folder and in those above it.
func inRepository(folder string) bool {
	dir, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return false
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		above := filepath.Dir(dir)
		if above == dir {
			return false
		}
		dir = above
	}
}

// run runs git in folder. An empty index means the one of the repository. The second
// result is what git warned about.
func run(ctx context.Context, folder, index string, args ...string) (out []byte, warnings string, err error) {
	cmd := subproc.Command(ctx, "git", append(settings[:len(settings):len(settings)], args...)...)
	cmd.Dir = folder
	cmd.Env = append(subproc.WithoutGit(os.Environ()), "GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	if index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+index)
	}
	cmd.WaitDelay = outputDelay
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err = cmd.Output()
	warnings = strings.TrimSpace(stderr.String())
	switch {
	case err == nil:
		return out, warnings, nil
	case ctx.Err() != nil:
		return nil, "", ctx.Err()
	case errors.Is(err, exec.ErrNotFound):
		return nil, "", ErrNotInstalled
	default:
		return nil, "", fmt.Errorf("git: %w: %s", err, warnings)
	}
}
