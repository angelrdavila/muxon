package impl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/process"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func runToolArgs(t *testing.T, tool tools.Tool, env *tools.Env, args map[string]any) tools.Result {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	res, err := tool.Run(context.Background(), env, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestCheckpointRestoresEveryKindOfChange(t *testing.T) {
	files := map[string]string{"package.json": "{}", "src/a.zz": "old a", "src/b.zz": "old b"}
	tests := []struct {
		name string
		tool tools.Tool
		args map[string]any
	}{
		{"write", NewWrite(), map[string]any{"path": "src/a.zz", "content": "new"}},
		{"new file", NewWrite(), map[string]any{"path": "lib/c.zz", "content": "new"}},
		{"delete", NewDelete(), map[string]any{"path": "src/a.zz"}},
		{"move", NewDelete(), map[string]any{"path": "src/a.zz", "dest": "src/moved.zz"}},
		{"shell", NewShell(), map[string]any{"argv": helperArgv(t, "edit")}},
		{"process", NewProcess(process.NewSet(), false), map[string]any{"action": "start", "argv": helperArgv(t, "edit")}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, ws := commandEnv(t)
			store := checkpoint.New(ws.Root(), "s")
			env.Checkpoints = store
			for name, content := range files {
				path := filepath.Join(ws.Root(), name)
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if res := runToolArgs(t, tt.tool, env, tt.args); !res.OK {
				t.Fatalf("edit = %+v", res)
			}
			if err := store.Seal(); err != nil {
				t.Fatal(err)
			}
			store.Begin()
			if res := runToolArgs(t, NewCheckpoint(), env, map[string]any{"action": "list"}); !res.OK {
				t.Errorf("list = %+v", res)
			}
			if res := runToolArgs(t, NewCheckpoint(), env, map[string]any{"action": "restore"}); !res.OK {
				t.Fatalf("restore = %+v", res)
			}
			got, err := ws.Files()
			if err != nil || len(got) != len(files) {
				t.Errorf("files = %v, %v, want %v", got, err, files)
			}
			for name, content := range files {
				b, err := os.ReadFile(filepath.Join(ws.Root(), name))
				if err != nil || string(b) != content {
					t.Errorf("%s = %q, %v, want %q", name, b, err, content)
				}
			}
			if res := runToolArgs(t, NewCheckpoint(), env, map[string]any{"action": "restore"}); res.OK || !strings.Contains(res.Text, "nothing to undo") {
				t.Errorf("second restore = %+v, want nothing to undo", res)
			}
		})
	}
}

func TestUndoKeepsFilesThatStoppedBeingIgnored(t *testing.T) {
	env, ws := commandEnv(t)
	env.Checkpoints = checkpoint.New(ws.Root(), "s")
	for name, content := range map[string]string{".gitignore": "private.cfg\n", "private.cfg": "mine"} {
		if err := os.WriteFile(filepath.Join(ws.Root(), name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if res := runShell(t, env, map[string]any{"argv": helperArgv(t, "unignore")}); !res.OK {
		t.Fatalf("result = %+v", res)
	}
	if res, err := env.Checkpoints.Undo(); err != nil || len(res.Unsaved) != 1 {
		t.Errorf("Undo() = %+v, %v, want private.cfg unsaved", res, err)
	}
	if b, err := os.ReadFile(filepath.Join(ws.Root(), "private.cfg")); err != nil || string(b) != "mine" {
		t.Errorf("private.cfg = %q, %v, want it untouched", b, err)
	}
}
