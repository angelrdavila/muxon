// Package git reads the git repository that a project is in. It changes nothing, takes
// no locks and does not use the network. Only [Run] can do more, if its command does.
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
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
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

// readOnly keeps git from writing the index and from downloading what a partial clone left out.
var readOnly = []string{"GIT_OPTIONAL_LOCKS=0", "GIT_NO_LAZY_FETCH=1"}

// InRepository reports whether git would find a repository for folder. Git looks for
// the same name in the folder and in those above it.
func InRepository(folder string) bool {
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

// Command is a git command for [Run].
type Command struct {
	// Folder is where git runs.
	Folder string
	// Index is a file to use as the index. Empty means the one of the repository.
	Index string
	// Input is what git reads.
	Input io.Reader
	Args  []string
}

// Run runs a git command with the settings of this package, so no hook and no other program
// that only watches the repository runs. The command may change the repository, and may fetch
// objects that a partial clone left out.
func Run(ctx context.Context, c Command) ([]byte, error) {
	out, _, err := start(ctx, c)
	return out, err
}

// run runs a command that only reads. An empty index means the one of the repository. The
// second result is what git warned about.
func run(ctx context.Context, folder, index string, args ...string) (out []byte, warnings string, err error) {
	return start(ctx, Command{Folder: folder, Index: index, Args: args}, readOnly...)
}

func start(ctx context.Context, c Command, env ...string) (out []byte, warnings string, err error) {
	cmd := subproc.Command(ctx, "git", append(settings[:len(settings):len(settings)], c.Args...)...)
	cmd.Dir, cmd.Stdin = c.Folder, c.Input
	cmd.Env = append(append(subproc.WithoutGit(os.Environ()), "GIT_TERMINAL_PROMPT=0"), env...)
	if c.Index != "" {
		cmd.Env = append(cmd.Env, "GIT_INDEX_FILE="+c.Index)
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

// Place says where a folder is in its repository.
type Place struct {
	// Top is the top folder of the repository.
	Top string
	// Inside is the path from Top to the folder, with slashes. It is empty for Top itself.
	Inside string
}

// Locate finds the repository that folder is in. It returns [ErrNoRepository] if there is none.
func Locate(ctx context.Context, folder string) (Place, error) {
	if !InRepository(folder) {
		return Place{}, ErrNoRepository
	}
	out, _, err := run(ctx, folder, "", "rev-parse", "--show-prefix")
	if err != nil {
		return Place{}, err
	}
	top, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return Place{}, err
	}
	prefix := strings.TrimSuffix(string(out), "\n")
	for range strings.Count(prefix, "/") {
		top = filepath.Dir(top)
	}
	return Place{Top: top, Inside: strings.TrimSuffix(prefix, "/")}, nil
}

// CopyIndex copies the index of the repository that folder is in to a file, which a command
// can then change. The error wraps [fs.ErrNotExist] when the repository has none yet.
func CopyIndex(ctx context.Context, folder, file string) error {
	out, _, err := run(ctx, folder, "", "rev-parse", "--git-path", "index")
	if err != nil {
		return err
	}
	original := filepath.FromSlash(strings.TrimSuffix(string(out), "\n"))
	if !filepath.IsAbs(original) {
		original = filepath.Join(folder, original)
	}
	return checkpoint.CopyIndex(original, file)
}
