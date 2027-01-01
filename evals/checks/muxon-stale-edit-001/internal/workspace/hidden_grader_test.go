package workspace_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

type hiddenStep struct {
	op, path, content string
}

func TestHiddenEditTracking(t *testing.T) {
	tests := []struct {
		name    string
		steps   []hiddenStep
		changed bool
	}{
		{"user edit before the first write is the starting point", []hiddenStep{
			{"read", "a.txt", ""}, {"user", "a.txt", "mine\n"}, {"read", "a.txt", ""},
		}, false},
		{"writing back the user's version is unchanged", []hiddenStep{
			{"read", "a.txt", ""}, {"user", "a.txt", "mine\n"}, {"read", "a.txt", ""},
			{"write", "a.txt", "two\n"}, {"write", "a.txt", "mine\n"},
		}, false},
		{"writing back the first version after a user edit is a change", []hiddenStep{
			{"read", "a.txt", ""}, {"user", "a.txt", "mine\n"}, {"read", "a.txt", ""}, {"write", "a.txt", "start\n"},
		}, true},
		{"undo after reading back", []hiddenStep{
			{"read", "a.txt", ""}, {"write", "a.txt", "two\n"}, {"read", "a.txt", ""}, {"write", "a.txt", "start\n"},
		}, false},
		{"read only", []hiddenStep{{"read", "a.txt", ""}, {"read", "a.txt", ""}}, false},
		{"created then read", []hiddenStep{{"write", "new.txt", "x\n"}, {"read", "new.txt", ""}}, true},
		{"created empty", []hiddenStep{{"write", "new.txt", ""}, {"read", "new.txt", ""}}, true},
		{"written without reading", []hiddenStep{{"write", "a.txt", "two\n"}, {"read", "a.txt", ""}}, true},
		{"rewritten with the same content", []hiddenStep{{"write", "a.txt", "start\n"}}, false},
		{"spellings share a record", []hiddenStep{
			{"read", "./a.txt", ""}, {"write", "a.txt", "two\n"}, {"write", "./a.txt", "three\n"}, {"read", "sub/./b.txt", ""},
			{"write", "sub//b.txt", "x\n"}, {"write", "sub/b.txt", "start\n"},
		}, true},
		{"undo through another spelling", []hiddenStep{
			{"write", "sub//b.txt", "x\n"}, {"read", "./sub/b.txt", ""}, {"write", "sub/b.txt", "start\n"},
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws := hiddenWorkspace(t)
			for i, step := range tt.steps {
				hiddenApply(t, ws, i, step)
			}
			if got := ws.Changed(); got != tt.changed {
				t.Errorf("Changed() = %t, want %t", got, tt.changed)
			}
		})
	}
}

func TestHiddenStaleEdits(t *testing.T) {
	tests := []struct {
		name  string
		steps []hiddenStep
		path  string
		stale bool
	}{
		{"user edit after a read", []hiddenStep{{"read", "a.txt", ""}, {"user", "a.txt", "mine\n"}}, "a.txt", true},
		{"user edit after a write", []hiddenStep{{"read", "a.txt", ""}, {"write", "a.txt", "two\n"}, {"user", "a.txt", "mine\n"}}, "a.txt", true},
		{"user restores the first version after a write", []hiddenStep{{"read", "a.txt", ""}, {"write", "a.txt", "two\n"}, {"user", "a.txt", "start\n"}}, "a.txt", true},
		{"user edit after a write without a read", []hiddenStep{{"write", "a.txt", "two\n"}, {"user", "a.txt", "mine\n"}}, "a.txt", true},
		{"user edit seen through another spelling", []hiddenStep{{"read", "./a.txt", ""}, {"user", "a.txt", "mine\n"}}, "a.txt", true},
		{"read again after the user edit", []hiddenStep{{"write", "a.txt", "two\n"}, {"user", "a.txt", "mine\n"}, {"read", "a.txt", ""}}, "a.txt", false},
		{"never seen", []hiddenStep{{"user", "a.txt", "mine\n"}}, "a.txt", false},
		{"deleted by the user", []hiddenStep{{"read", "a.txt", ""}, {"remove", "a.txt", ""}}, "a.txt", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ws := hiddenWorkspace(t)
			for i, step := range tt.steps {
				hiddenApply(t, ws, i, step)
			}
			err := ws.CheckFresh(tt.path)
			if (err != nil) != tt.stale {
				t.Fatalf("CheckFresh(%q) = %v, want stale %t", tt.path, err, tt.stale)
			}
			if err != nil && !strings.Contains(err.Error(), "file changed since you read it") {
				t.Errorf("error = %q", err)
			}
		})
	}
}

func hiddenWorkspace(t *testing.T) *workspace.Workspace {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "sub/b.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("start\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func hiddenApply(t *testing.T, ws *workspace.Workspace, i int, step hiddenStep) {
	t.Helper()
	disk := filepath.Join(ws.Root(), filepath.FromSlash(step.path))
	var err error
	switch step.op {
	case "read":
		var b []byte
		if b, err = ws.ReadFile(step.path); err == nil {
			ws.NoteReadRange(step.path, b, 1, 1)
		}
	case "write":
		if err = ws.CheckFresh(step.path); err == nil {
			err = ws.WriteFile(step.path, []byte(step.content))
		}
	case "user":
		err = os.WriteFile(disk, []byte(step.content), 0o644)
	case "remove":
		err = os.Remove(disk)
	}
	if err != nil {
		t.Fatalf("step %d %s %s: %v", i+1, step.op, step.path, err)
	}
}
