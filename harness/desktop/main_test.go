package main

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/mask"
)

// crashMode is set for the program that TestLogAndCrashes starts, and says when it crashes.
const crashMode = "MUXON_TEST_CRASH"

func TestMain(m *testing.M) {
	if mode := os.Getenv(crashMode); mode != "" {
		if err := crash(mode); err != nil {
			slog.Error("the test did not get to the crash", "err", err)
		}
		os.Exit(3)
	}
	os.Exit(m.Run())
}

// crash logs something and ends the program with a panic, while an incognito chat is open or not.
func crash(mode string) error {
	if err := openLog(); err != nil {
		return err
	}
	mask.Add("ZORP", "log-value-zq23")
	slog.Error("before", "err", "log-value-zq23 zorp1")
	if mode != "normal" {
		chat, err := app.NewIncognitoFolder()
		if err != nil {
			return err
		}
		slog.With("chat", "zorp2").Error("during", "err", "log-value-zq23 zorp3")
		if mode == "after" {
			if err := chat.Discard(context.Background()); err != nil {
				return err
			}
			slog.Error("after", "err", "log-value-zq23 zorp4")
		}
	}
	panic("zorp5")
}

func TestLogAndCrashes(t *testing.T) {
	t.Parallel()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for mode, want := range map[string]struct{ has, lacks []string }{
		"normal": {has: []string{"[secret:ZORP] zorp1", "zorp5"}},
		"during": {has: []string{"[secret:ZORP] zorp1", "during"}, lacks: []string{"zorp2", "zorp3", "zorp5", "goroutine"}},
		"after":  {has: []string{"[secret:ZORP] zorp4", "zorp5"}, lacks: []string{"zorp2", "zorp3"}},
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			home, temp := t.TempDir(), t.TempDir()
			cmd := exec.CommandContext(t.Context(), program)
			cmd.Env = append(os.Environ(), crashMode+"="+mode, "MUXON_HOME="+home, "TMPDIR="+temp, "TMP="+temp, "TEMP="+temp)
			out, err := cmd.CombinedOutput()
			if exit := (*exec.ExitError)(nil); !errors.As(err, &exit) || !strings.Contains(string(out), "zorp5") {
				t.Fatalf("the program did not crash: %v\n%s", err, out)
			}
			raw, err := os.ReadFile(filepath.Join(home, "desktop.log"))
			if err != nil {
				t.Fatal(err)
			}
			log := string(raw)
			if strings.Contains(log, "log-value") {
				t.Error("the log has the value of a secret")
			}
			for _, text := range want.has {
				if !strings.Contains(log, text) {
					t.Errorf("the log lacks %q:\n%s", text, log)
				}
			}
			for _, text := range want.lacks {
				if strings.Contains(log, text) {
					t.Errorf("the log has %q:\n%s", text, log)
				}
			}
		})
	}
}
