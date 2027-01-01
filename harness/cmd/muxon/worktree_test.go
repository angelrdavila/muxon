package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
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
	placeIn := func(dir string, args ...string) (app.SessionOptions, string, error) {
		var said strings.Builder
		cmd := &cobra.Command{}
		cmd.SetErr(&said)
		cmd.Flags().Bool("worktree", false, "")
		cmd.Flags().Bool("uncommitted", false, "")
		if err := cmd.Flags().Parse(args); err != nil {
			t.Fatal(err)
		}
		at, err := sessionPlace(t.Context(), cmd, dir)
		return at, said.String(), err
	}
	place := func(args ...string) (app.SessionOptions, error) {
		at, _, err := placeIn(project, args...)
		return at, err
	}
	for _, name := range []string{"worktree", "uncommitted"} {
		if rootCmd.Flags().Lookup(name) == nil || chatCmd.Flags().Lookup(name) == nil {
			t.Errorf("there is no flag --%s", name)
		}
	}

	if at, err := place(); err != nil || at.Workspace != project || at.Worktree != nil {
		t.Errorf("without flags, sessionPlace() = %+v, %v", at, err)
	}
	for want, flags := range map[string][]string{"needs --worktree": {"--uncommitted"}, "muxon trust add": {"--worktree"}, "--worktree=false": {"--worktree"}} {
		_, err := place(flags...)
		if exit, ok := errors.AsType[exitError](err); !ok || exit.code != 3 || !strings.Contains(exit.msg, want) {
			t.Errorf("with %v, sessionPlace() = %v, want %q", flags, err, want)
		}
	}
	if err := app.TrustProject(project); err != nil {
		t.Fatal(err)
	}
	at, err := place("--worktree", "--uncommitted")
	if err != nil || at.Worktree == nil || at.Worktree.Project != project || at.Workspace != at.Worktree.Folder {
		t.Fatalf("sessionPlace() = %+v, %v", at, err)
	}
	if err := at.Worktree.Discard(t.Context()); err != nil {
		t.Error(err)
	}

	if err := config.SetAlwaysWorktree(true); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{nil, {"--uncommitted"}} {
		at, err := place(args...)
		if err != nil || at.Worktree == nil || at.Worktree.Project != project {
			t.Fatalf("with the setting and %v, sessionPlace() = %+v, %v", args, at, err)
		}
		if err := at.Worktree.Discard(t.Context()); err != nil {
			t.Error(err)
		}
	}
	if at, err := place("--worktree=false"); err != nil || at.Worktree != nil || at.Workspace != project {
		t.Errorf("with the setting and --worktree=false, sessionPlace() = %+v, %v", at, err)
	}
	plain := t.TempDir()
	if at, said, err := placeIn(plain); err != nil || at.Worktree != nil || at.Workspace != plain || said != "" {
		t.Errorf("without git, sessionPlace() = %+v, %v, and it says %q", at, err, said)
	}
	path, err := config.UserConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("[worktree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if at, said, err := placeIn(project); err != nil || at.Workspace != project || !strings.Contains(said, "config.toml") {
		t.Errorf("with a broken config.toml, sessionPlace() = %+v, %v, and it says %q", at, err, said)
	}
}
