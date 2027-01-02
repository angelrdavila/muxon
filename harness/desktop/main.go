// Command desktop is the muxon desktop app.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"runtime/debug"
	"time"

	"github.com/angelrdavila/muxon/harness/desktop/internal/platform"
	"github.com/angelrdavila/muxon/harness/desktop/internal/ui"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

var version = "dev"

func main() {
	if err := openLog(); err != nil {
		slog.Warn("no log file", "err", err)
	}
	flag.Usage = func() { fmt.Fprintln(flag.CommandLine.Output(), "usage: muxon-desktop [folder]") }
	flag.Parse()
	folder := flag.Arg(0)
	if folder != "" {
		if abs, err := filepath.Abs(folder); err == nil {
			folder = abs
		}
	}
	adoptLoginPath()
	if err := ui.Run(ui.Options{Version: version, Folder: folder}); err != nil {
		slog.Error("the window did not open", "err", err)
		platform.Alert("muxon can't open its window", err.Error()+"\n\nThe muxon command still works in a terminal.")
		os.Exit(1)
	}
}

// openLog sends logs and crashes to ~/.muxon/desktop.log, because an app without a
// console has nowhere else to show them. The log of the last start is kept beside it.
// While an incognito chat is open, neither has anything that could be a part of it.
func openLog() error {
	home, err := config.MuxonHome()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	path := filepath.Join(home, "desktop.log")
	if err := os.Rename(path, filepath.Join(home, "desktop.previous.log")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	return keepLog(file)
}

// keepLog writes logs and crashes to file.
func keepLog(file *os.File) error {
	slog.SetDefault(slog.New(app.LogHandler(slog.NewTextHandler(mask.Log{To: file}, nil))))
	app.OnIncognito(func(active bool) {
		to := file
		if active {
			to = nil
		}
		if err := debug.SetCrashOutput(to, debug.CrashOptions{}); err != nil {
			slog.Error("choose where a crash is written", "err", err)
		}
	})
	return debug.SetCrashOutput(file, debug.CrashOptions{})
}

// adoptLoginPath lets muxon find the programs that the user has in a terminal.
func adoptLoginPath() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := subproc.AdoptLoginPath(ctx); err != nil {
		slog.Warn("use the PATH of the login shell", "err", err)
	}
}
