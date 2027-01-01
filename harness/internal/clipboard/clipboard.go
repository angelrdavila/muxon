// Package clipboard reads the pictures and files that the user copied. Text is left to the
// interfaces, which already paste it.
package clipboard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const (
	// maxData bounds what one read takes from the clipboard. A copied picture is often not
	// compressed, and two large screens make more than 64 MiB.
	maxData = 1 << 28
	// maxOutput is maxData in base64.
	maxOutput = maxData/3*4 + 1<<10
	// maxWait bounds a read, because the program that the content is from may have to
	// make it first, or not answer.
	maxWait = 10 * time.Second
)

var (
	errRemote = errors.New("muxon runs on another computer over SSH and can't see your clipboard. Copy the picture to that computer and write its full path in your goal")
	errSlow   = errors.New("the program that you copied from does not answer. Copy it again")
	errLocked = errors.New("another program is using the clipboard. Try again in a moment")
	errLarge  = errors.New("what you copied is too large")
)

// Content is what the user copied, without any text. It is empty if that is nothing that
// muxon can use.
type Content struct {
	// Files are the whole paths of copied files.
	Files []string
	// Image is a copied picture, as the content of a picture file.
	Image []byte
	// Bitmap is a copied picture as a Windows DIB. It is set only without Image.
	Bitmap []byte
}

// Read returns what is on the clipboard of the system. It can take seconds, and leaves no
// files behind. Call it only when the user pastes.
func Read(ctx context.Context) (Content, error) {
	return readWithin(ctx, maxWait, runtime.GOOS, os.Getenv)
}

func readWithin(ctx context.Context, wait time.Duration, system string, getenv func(string) string) (Content, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, wait, errSlow)
	defer cancel()
	content, err := read(ctx, system, getenv)
	if err != nil && ctx.Err() != nil {
		return Content{}, context.Cause(ctx)
	}
	return content, err
}

func read(ctx context.Context, system string, getenv func(string) string) (Content, error) {
	remote := getenv("SSH_CONNECTION") != "" || getenv("SSH_TTY") != ""
	switch {
	case system != "windows" && system != "darwin":
		return readUnix(ctx, getenv, remote)
	case remote:
		return Content{}, errRemote
	case system == "darwin":
		return readMac(ctx)
	default:
		return readWindows(ctx)
	}
}

// output runs a program of the system and returns what it prints.
func output(ctx context.Context, argv ...string) ([]byte, error) {
	cmd := subproc.Command(ctx, argv[0], argv[1:]...)
	cmd.WaitDelay = time.Second
	out, problem := &limited{}, subproc.NewTail(1<<10)
	cmd.Stdout, cmd.Stderr = out, problem
	err := cmd.Run()
	var failed *exec.ExitError
	switch {
	case out.full:
		return nil, errLarge
	case err == nil:
		return out.data.Bytes(), nil
	case errors.As(err, &failed):
		if said := strings.TrimSpace(subproc.PlainText(problem.String())); said != "" {
			return nil, fmt.Errorf("%s could not read the clipboard: %s", argv[0], said)
		}
	}
	return nil, fmt.Errorf("%s could not read the clipboard: %w", argv[0], err)
}

// limited keeps up to maxOutput bytes and fails after that, which ends the program.
type limited struct {
	data bytes.Buffer
	full bool
}

func (l *limited) Write(p []byte) (int, error) {
	if l.data.Len()+len(p) > maxOutput {
		l.full = true
		return 0, errLarge
	}
	return l.data.Write(p)
}
