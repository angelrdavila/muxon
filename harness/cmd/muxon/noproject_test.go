package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/pflag"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// noProjectCLI sets a muxon home and an empty current directory, where new chats would get a
// worktree, and a model that writes a poem. run is what the muxon command does with args.
func noProjectCLI(t *testing.T) (home string, run func(args ...string) (string, error)) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("MUXON_HOME", home)
	t.Setenv("MUXON_TRUST", "")
	t.Chdir(t.TempDir())
	if err := config.SetAlwaysWorktree(true); err != nil {
		t.Fatal(err)
	}
	write, err := json.Marshal(map[string]string{"path": "poem.md", "content": "Roses"})
	if err != nil {
		t.Fatal(err)
	}
	replies, err := json.Marshal([]provider.Response{
		{ToolCalls: []provider.ToolCall{{ID: "1", Name: "write", Arguments: write}}},
		{ToolCalls: []provider.ToolCall{{ID: "2", Name: "finish", Arguments: []byte(`{"summary":"Done"}`)}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "script.json")
	if err := os.WriteFile(script, replies, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUXON_SCRIPTED_PROVIDER_FILE", script)
	t.Cleanup(func() { rootCmd.SetArgs(nil) })
	return home, func(args ...string) (string, error) {
		t.Helper()
		var out bytes.Buffer
		rootCmd.SetOut(&out)
		rootCmd.SetErr(&out)
		rootCmd.SetArgs(args)
		err := rootCmd.Execute()
		reset := func(f *pflag.Flag) {
			if f.Changed {
				_ = f.Value.Set(f.DefValue)
				f.Changed = false
			}
		}
		rootCmd.PersistentFlags().VisitAll(reset)
		for _, cmd := range append(rootCmd.Commands(), rootCmd) {
			cmd.Flags().VisitAll(reset)
		}
		return out.String(), err
	}
}

// poemChat runs a goal without a project that writes poem.md, and returns the folder of the chat.
func poemChat(t *testing.T, home string, run func(args ...string) (string, error)) (folder string) {
	t.Helper()
	if out, err := run("run", "--no-project", "-p", "Write a poem"); err != nil {
		t.Fatalf("run --no-project: %v\n%s", err, out)
	}
	folders, err := filepath.Glob(filepath.Join(home, "chats", "*"))
	if err != nil || len(folders) != 1 {
		t.Fatalf("the chats are in %q, %v", folders, err)
	}
	return folders[0]
}

func TestNoProjectCommands(t *testing.T) {
	home, run := noProjectCLI(t)
	if out, err := run("resume", "--no-project", "--list"); err != nil || !strings.Contains(out, "No sessions") {
		t.Errorf("before the first chat: %v\n%s", err, out)
	}
	folder := poemChat(t, home, run)
	if data, err := os.ReadFile(filepath.Join(folder, "poem.md")); err != nil || string(data) != "Roses" {
		t.Errorf("the poem is %q, %v", data, err)
	}
	if here, err := os.ReadDir("."); err != nil || len(here) > 0 {
		t.Errorf("the current folder has %v, %v", here, err)
	}
	out, err := run("resume", "--no-project", "--list", "--json")
	var line savedLine
	if err != nil || json.Unmarshal([]byte(out), &line) != nil || line.Title != "Write a poem" || line.ID != filepath.Base(folder) {
		t.Errorf("resume --no-project --list = %v\n%s", err, out)
	}
	if out, err := run("resume", "--list"); err != nil || strings.Contains(out, "poem") {
		t.Errorf("the chat is listed in a project: %v\n%s", err, out)
	}
}

func TestNoProjectDocuments(t *testing.T) {
	home, run := noProjectCLI(t)
	folder := poemChat(t, home, run)
	if err := app.KeepShown(t.Context(), folder, folder, filepath.Base(folder), filepath.Join(folder, "poem.md")); err != nil {
		t.Fatal(err)
	}
	if out, err := run("docs", "--all"); err != nil || !strings.Contains(out, "No project · Write a poem\n") {
		t.Errorf("docs --all = %v\n%s", err, out)
	}
}

func TestNoProjectRefusals(t *testing.T) {
	home, run := noProjectCLI(t)
	folder := poemChat(t, home, run)
	for want, args := range map[string][]string{
		"does not go with a path":        {"chat", "--no-project", "."},
		"does not go with --worktree":    {"--no-project", "--worktree"},
		"does not go with --directory":   {"resume", "--no-project", "-C", "."},
		"does not go with --eval":        {"run", "--no-project", "-p", "x", "--eval", "task.json"},
		"--incognito does not go with a": {"chat", "--incognito", "."},
		"--incognito does not go with -": {"chat", "--incognito", "--worktree"},
		"there is none to resume":        {"resume", "--incognito", "--no-project"},
		"has nobody to ask":              {"run", "--incognito", "-p", "x"},
		"Use --no-project for such a ch": {"run", "-C", folder, "-p", "x"},
	} {
		_, err := run(args...)
		if exit, ok := errors.AsType[exitError](err); !ok || exit.code != 3 || !strings.Contains(exit.msg, want) {
			t.Errorf("muxon %q = %v, want %q", args, err, want)
		}
	}
}

func TestChatPlace(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	if err := config.SetAlwaysWorktree(true); err != nil {
		t.Fatal(err)
	}
	at, err := chatPlace(t.Context())
	if err != nil || at.NoProject == nil || at.Worktree != nil || at.Workspace != at.NoProject.Folder {
		t.Fatalf("chatPlace() = %+v, %v", at, err)
	}
	session := app.NewSession(at)
	if !session.NoProject() || !session.Trusted() {
		t.Errorf("the session has no project: %t, trusted %t", session.NoProject(), session.Trusted())
	}
	session.Close()
	if _, err := os.Stat(at.Workspace); !os.IsNotExist(err) {
		t.Errorf("the folder of an unused chat is still there: %v", err)
	}
}

func TestIncognitoPlace(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	at, err := incognitoPlace()
	if err != nil {
		t.Fatal(err)
	}
	session := app.NewSession(at)
	if !session.Incognito() || !session.Trusted() {
		t.Errorf("the session is incognito: %t, trusted %t", session.Incognito(), session.Trusted())
	}
	session.Close()
	if _, err := os.Stat(at.Workspace); !os.IsNotExist(err) {
		t.Errorf("the folder of the chat is still there: %v", err)
	}
}
