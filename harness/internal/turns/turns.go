// Package turns limits how many long commands the agents of a user run at once, in all
// muxon programs together, because those commands share one computer. A turn is a file in
// muxon's home folder that its program keeps locked, so a program that dies gives it back.
package turns

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/filelock"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const (
	// Most is how many long commands run at once. With two, a command that hangs does not
	// hold up all the others.
	Most = 2
	// Long is the time limit above which a command needs a turn. What a command may take is
	// known before it runs, whatever it is, and a short one never waits for a long one.
	Long = 2 * time.Minute

	lookEvery = 250 * time.Millisecond
)

// Take waits for a turn for a command that may run for limit, and calls waiting first if
// there is none yet. The caller must call release when the command has ended. The error is
// that of ctx. A command gets no turn and never waits if it is not [Long], if muxon itself
// runs inside a command that may have one, or if files can't be locked.
func Take(ctx context.Context, limit time.Duration, waiting func()) (release func(), err error) {
	if limit <= Long || os.Getenv(subproc.YieldsEnv) != "" {
		return func() {}, nil
	}
	files, err := open()
	if err != nil {
		return unlimited(files, err), nil
	}
	told := false
	for {
		for _, file := range files {
			err := filelock.Try(file)
			if errors.Is(err, filelock.ErrHeld) {
				continue
			}
			if err != nil {
				return unlimited(files, err), nil
			}
			closeAll(files, file)
			return sync.OnceFunc(func() { closeAll([]*os.File{file}, nil) }), nil
		}
		if !told {
			told = true
			waiting()
		}
		select {
		case <-ctx.Done():
			closeAll(files, nil)
			return func() {}, ctx.Err()
		case <-time.After(lookEvery):
		}
	}
}

func unlimited(files []*os.File, err error) (release func()) {
	slog.Warn("long commands of several sessions can run at once", "err", err)
	closeAll(files, nil)
	return func() {}
}

// open returns a file for each turn. The caller must close those that it returns with an
// error, too.
func open() ([]*os.File, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return nil, err
	}
	folder := filepath.Join(home, "turns")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	var files []*os.File
	for i := range Most {
		file, err := os.OpenFile(filepath.Join(folder, fmt.Sprint(i+1)), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: the path is always in muxon's home folder
		if err != nil {
			return files, err
		}
		files = append(files, file)
	}
	return files, nil
}

func closeAll(files []*os.File, except *os.File) {
	for _, file := range files {
		if file == except {
			continue
		}
		if err := file.Close(); err != nil {
			slog.Warn("could not close the file of a turn", "err", err)
		}
	}
}
