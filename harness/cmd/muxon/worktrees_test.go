package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

func TestListWorktrees(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := filepath.Join(t.TempDir(), "zorp")
	if err := os.Mkdir(project, 0o755); err != nil {
		t.Fatal(err)
	}
	list := func(dir string, asJSON bool) (string, error) {
		var out bytes.Buffer
		err := listWorktrees(t.Context(), &out, dir, asJSON)
		return out.String(), err
	}
	refused := func(want string) {
		t.Helper()
		_, err := list(project, false)
		if exit, ok := errors.AsType[exitError](err); !ok || exit.code != 3 || !strings.Contains(exit.msg, want) {
			t.Errorf("listWorktrees() = %v, want %q", err, want)
		}
	}
	refused("not in a git repository")
	inside := filepath.Join(project, "inside")
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=Zorp", "-c", "user.email=zorp@example.com", "commit", "-q", "--allow-empty", "-m", "x"}, {"worktree", "add", "-q", "-b", "quux", inside}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	refused("muxon trust add " + project)
	if err := app.TrustProject(project); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inside, "a.zz"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	text, err := list(inside, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"  main (the repository's own folder)\n", "* quux\n    1 uncommitted file · All commits in main\n", "1 worktree · ", "compared with main."} {
		if !strings.Contains(text, want) {
			t.Errorf("the list does not have %q:\n%s", want, text)
		}
	}

	text, err = list(project, true)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) != 2 {
		t.Fatalf("got\n%s", text)
	}
	var got []worktreeLine
	for _, line := range lines {
		var w worktreeLine
		if err := json.Unmarshal([]byte(line), &w); err != nil {
			t.Fatal(err)
		}
		got = append(got, w)
	}
	if w := got[0]; !w.Main || !w.Current || w.Branch != "main" || w.Base != "main" || w.Bytes == nil {
		t.Errorf("the first line is %+v", w)
	}
	if w := got[1]; w.Main || w.Current || w.Branch != "quux" || *w.Changed != 1 || *w.Unmerged != 0 || w.LastChange == nil || w.Sessions == nil {
		t.Errorf("the second line is %+v", w)
	}
}

func TestResumeCommand(t *testing.T) {
	t.Parallel()
	s := app.SessionInfo{ID: "1", Project: filepath.Join("a b", "c")}
	if got := resumeCommand(s.Project, s); got != "muxon resume 1" {
		t.Errorf("in the project: %s", got)
	}
	if got, want := resumeCommand("d", s), `muxon resume -C "`+s.Project+`" 1`; got != want {
		t.Errorf("elsewhere: %s, want %s", got, want)
	}
}

func TestDeleteWorktrees(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := t.TempDir()
	run := func(folder string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = folder
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run(project, "init", "-q", "-b", "main")
	run(project, "-c", "user.name=Zorp", "-c", "user.email=zorp@example.com", "commit", "-q", "--allow-empty", "-m", "x")
	folders := map[string]string{}
	for _, name := range []string{"clean", "named", "changed"} {
		folders[name] = filepath.Join(t.TempDir(), "w-"+name)
		run(project, "worktree", "add", "-q", "-b", name, folders[name])
	}
	if err := os.WriteFile(filepath.Join(folders["changed"], "a.zz"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := app.TrustProject(project); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		do         deletion
		want, left string
	}{
		{deletion{}, "--merged or --all", "clean named changed"},
		{deletion{all: true, merged: true}, "--merged or --all", "clean named changed"},
		{deletion{names: []string{"zorp"}}, "no worktree has", "clean named changed"},
		{deletion{names: []string{"main"}}, "own folder", "clean named changed"},
		{deletion{names: []string{folders["named"]}}, "Deleted 1 of 1", "clean changed"},
		{deletion{names: []string{"changed"}}, "Add --yes", "clean changed"},
		{deletion{all: true}, "Add --yes", "clean changed"},
		{deletion{merged: true}, "Deleted 1 of 1", "changed"},
		{deletion{merged: true}, "no worktree to delete", "changed"},
		{deletion{all: true, yes: true}, "Deleted 1 of 1", ""},
	} {
		var out bytes.Buffer
		err := deleteWorktrees(t.Context(), &out, project, step.do)
		text := out.String()
		if err != nil {
			text += err.Error()
		}
		var left []string
		for _, name := range []string{"clean", "named", "changed"} {
			if _, err := os.Stat(folders[name]); err == nil {
				left = append(left, name)
			}
		}
		if !strings.Contains(text, step.want) || strings.Join(left, " ") != step.left {
			t.Errorf("%+v: %q, left %q", step.do, text, left)
		}
	}
}
