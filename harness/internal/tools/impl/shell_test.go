package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

const (
	helperModeKey  = "MUXON_TEST_HELPER"
	helperFilesKey = "MUXON_TEST_HELPER_FILES"
)

// TestHelperProcess is the program that command tests run.
func TestHelperProcess(t *testing.T) {
	t.Parallel()
	switch os.Getenv(helperModeKey) {
	case "":
		t.Skip("only runs as a subprocess")
	case "sleep":
		fmt.Println("started")
		time.Sleep(time.Minute)
	case "fail":
		fmt.Println("\x1b[31mError: broken\x1b[0m")
		os.Exit(3)
	case "env":
		fmt.Printf("key=%q\n", os.Getenv("CUSTOM_MODEL_KEY"))
	case "unignore":
		if err := os.WriteFile(".gitignore", nil, 0o600); err != nil {
			t.Fatal(err)
		}
	case "write":
		for _, name := range strings.Fields(os.Getenv(helperFilesKey)) {
			if err := errors.Join(os.MkdirAll(filepath.Dir(name), 0o755), os.WriteFile(name, []byte("changed by the command"), 0o600)); err != nil {
				t.Fatal(err)
			}
		}
	case "remove":
		for _, name := range strings.Fields(os.Getenv(helperFilesKey)) {
			if err := os.RemoveAll(name); err != nil {
				t.Fatal(err)
			}
		}
	case "edit":
		for _, name := range []string{"app.test.js", "package.json"} {
			if err := os.WriteFile(name, []byte("changed by the command"), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func helperArgv(t *testing.T, mode string) []string {
	t.Helper()
	t.Setenv(helperModeKey, mode)
	return []string{os.Args[0], "-test.run=^TestHelperProcess$", "-test.v"}
}

func commandEnv(t *testing.T) (*tools.Env, *workspace.Workspace) {
	t.Helper()
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &tools.Env{Workspace: ws, Trusted: true, AutoApprove: true, Session: &tools.SessionState{}}, ws
}

func runShell(t *testing.T, env *tools.Env, args map[string]any) tools.Result {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	res, err := NewShell().Run(context.Background(), env, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestShellReportsFailure(t *testing.T) {
	env, ws := commandEnv(t)
	res := runShell(t, env, map[string]any{"argv": helperArgv(t, "fail")})
	if res.OK || !strings.Contains(res.Text, "exit code 3") || !strings.Contains(res.Text, "Error: broken") || strings.Contains(res.Text, "\x1b") {
		t.Errorf("result = %+v, want exit code 3 and plain output", res)
	}
	if ws.Changed() || env.Session.CommandsRun != 1 {
		t.Errorf("Changed() = %t, CommandsRun = %d, want false and 1", ws.Changed(), env.Session.CommandsRun)
	}
}

func TestShellTimeout(t *testing.T) {
	env, _ := commandEnv(t)
	started := time.Now()
	res := runShell(t, env, map[string]any{"argv": helperArgv(t, "sleep"), "timeout_seconds": 1})
	if res.OK || !strings.Contains(res.Text, "timeout_seconds") || !strings.Contains(res.Text, "start it with process") {
		t.Errorf("result = %+v, want a timeout", res)
	}
	if took := time.Since(started); took > 20*time.Second {
		t.Errorf("took %s after a 1s timeout", took)
	}
}

func TestShellHidesProviderKeys(t *testing.T) {
	t.Setenv("CUSTOM_MODEL_KEY", "hidden-value")
	env, _ := commandEnv(t)
	env.ScrubKeys = []string{"CUSTOM_MODEL_KEY"}
	res := runShell(t, env, map[string]any{"argv": helperArgv(t, "env")})
	if !res.OK || !strings.Contains(res.Text, `key=""`) {
		t.Errorf("result = %+v, want an empty key", res)
	}
}

func TestShellRecordsChangedFiles(t *testing.T) {
	env, ws := commandEnv(t)
	if err := os.WriteFile(ws.Root()+"/package.json", []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if res := runShell(t, env, map[string]any{"argv": helperArgv(t, "edit")}); !res.OK {
		t.Fatalf("result = %+v", res)
	}
	if !ws.Changed() {
		t.Error("Changed() = false after the command wrote files")
	}
	if got := env.Session.ProtectedFilesChanged; len(got) != 1 || got[0] != "package.json" {
		t.Errorf("ProtectedFilesChanged = %v, want package.json", got)
	}
	if got := env.Session.CandidateTestFiles; len(got) != 1 || got[0] != "app.test.js" {
		t.Errorf("CandidateTestFiles = %v, want app.test.js", got)
	}
}

func TestShellUsesTheProjectsTestFiles(t *testing.T) {
	env, _ := commandEnv(t)
	env.TestPaths = verifier.NewTestPaths([]string{"package.json", "!app.test.js"})
	if res := runShell(t, env, map[string]any{"argv": helperArgv(t, "edit")}); !res.OK {
		t.Fatalf("result = %+v", res)
	}
	if got := env.Session.CandidateTestFiles; len(got) != 1 || got[0] != "package.json" {
		t.Errorf("CandidateTestFiles = %v, want package.json", got)
	}
}

func TestShellRejects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		args map[string]any
		edit func(*tools.Env)
		want string
	}{
		{"untrusted", map[string]any{"argv": []string{"go", "version"}}, func(e *tools.Env) { e.Trusted = false }, "not trusted"},
		{"benchmark", map[string]any{"argv": []string{"go", "version"}}, func(e *tools.Env) { e.BenchmarkPolicy = &tools.BenchmarkPolicy{} }, "benchmark"},
		{"not approved", map[string]any{"argv": []string{"go", "version"}}, func(e *tools.Env) { e.AutoApprove = false }, "approval"},
		{"outside", map[string]any{"argv": []string{"go", "version"}, "cwd": "../"}, nil, "escapes"},
		{"string argv", map[string]any{"argv": "go version"}, nil, "list of words"},
		{"one long word", map[string]any{"argv": []string{"go version"}}, nil, "own argv item"},
		{"shell string", map[string]any{"argv": []string{"sh", "-c", "ls"}}, nil, "not allowed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, _ := commandEnv(t)
			if tt.edit != nil {
				tt.edit(env)
			}
			if res := runShell(t, env, tt.args); res.OK || !strings.Contains(res.Text, tt.want) {
				t.Errorf("result = %+v, want a failure containing %q", res, tt.want)
			}
		})
	}
}

func TestFetchesWeb(t *testing.T) {
	t.Parallel()
	tests := map[string]bool{
		"http://localhost:3000/api":   false,
		"http://127.0.0.1:8080":       false,
		"http://[::1]:5173/":          false,
		"src/app.ts":                  false,
		"https://example.com":         true,
		"--url=http://example.com/a":  true,
		"http://localhost.example.io": true,
		"http://localhost@example.io": true,
	}
	for arg, want := range tests {
		if got := fetchesWeb([]string{"curl", arg}); got != want {
			t.Errorf("fetchesWeb(%q) = %t, want %t", arg, got, want)
		}
	}
}
