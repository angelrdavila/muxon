package main

import (
	"errors"
	"os/exec"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

func TestSessionPlace(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=Zorp", "-c", "user.email=zorp@example.com", "commit", "-q", "--allow-empty", "-m", "x"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	place := func(flags ...string) (app.SessionOptions, error) {
		cmd := &cobra.Command{}
		cmd.Flags().AddFlagSet(chatCmd.Flags())
		for _, name := range []string{"worktree", "uncommitted"} {
			if err := cmd.Flags().Set(name, "false"); err != nil {
				t.Fatal(err)
			}
		}
		for _, name := range flags {
			if err := cmd.Flags().Set(name, "true"); err != nil {
				t.Fatal(err)
			}
		}
		return sessionPlace(t.Context(), cmd, project)
	}
	t.Cleanup(func() { _, _ = place() })

	if at, err := place(); err != nil || at.Workspace != project || at.Worktree != nil {
		t.Errorf("without flags, sessionPlace() = %+v, %v", at, err)
	}
	for want, flags := range map[string][]string{"needs --worktree": {"uncommitted"}, "muxon trust add": {"worktree"}} {
		_, err := place(flags...)
		if exit, ok := errors.AsType[exitError](err); !ok || exit.code != 3 || !strings.Contains(exit.msg, want) {
			t.Errorf("with %v, sessionPlace() = %v, want %q", flags, err, want)
		}
	}
	if err := app.TrustProject(project); err != nil {
		t.Fatal(err)
	}
	at, err := place("worktree", "uncommitted")
	if err != nil || at.Worktree == nil || at.Worktree.Project != project || at.Workspace != at.Worktree.Folder {
		t.Fatalf("sessionPlace() = %+v, %v", at, err)
	}
	if err := at.Worktree.Discard(t.Context()); err != nil {
		t.Error(err)
	}
}
