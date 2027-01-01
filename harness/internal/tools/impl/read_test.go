package impl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

func TestReadSlice(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	if err := os.WriteFile(path, []byte("a\nb\nc\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	env := &tools.Env{Workspace: ws, Trusted: true}
	args, _ := json.Marshal(map[string]interface{}{"path": "f.txt", "start_line": 2, "end_line": 2})
	res, err := NewRead().Run(context.Background(), env, args)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK || !strings.Contains(res.Text, "b") {
		t.Fatalf("got %+v", res)
	}
}

func TestReadSaysWhereTheFileGoesOn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	for name, text := range map[string]string{"three.zz": "a\nb\nc\n", "open.zz": "a\nb\nc", "empty.zz": ""} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	env := &tools.Env{Workspace: ws, Trusted: true}
	for _, tc := range []struct {
		file        string
		first, last int
		want        string
	}{
		{"three.zz", 1, 2, "a\nb\n[Lines 1 to 2 of 3. The rest starts at line 3.]"},
		{"three.zz", 1, 3, "a\nb\nc"},
		{"three.zz", 1, 400, "a\nb\nc\n"},
		{"three.zz", 4, 9, "[The file ends at line 3.]"},
		{"three.zz", 0, 0, "a\n[Lines 1 to 1 of 3. The rest starts at line 2.]"},
		{"open.zz", 2, 400, "b\nc"},
		{"open.zz", 2, 2, "b\n[Lines 2 to 2 of 3. The rest starts at line 3.]"},
		{"empty.zz", 1, 400, "[The file is empty.]"},
	} {
		args, err := json.Marshal(map[string]any{"path": tc.file, "start_line": tc.first, "end_line": tc.last})
		if err != nil {
			t.Fatal(err)
		}
		res, err := NewRead().Run(context.Background(), env, args)
		if err != nil {
			t.Fatal(err)
		}
		if want := tools.OK(env, "read", tc.want, 0, 0); res.Text != want.Text || !res.OK {
			t.Errorf("%s, lines %d to %d: got %q, want %q", tc.file, tc.first, tc.last, res.Text, want.Text)
		}
	}
}

func TestReadDeniesEnv(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("SECRET=1"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	env := &tools.Env{Workspace: ws, Trusted: true, Policy: security.NewPolicy()}
	args, _ := json.Marshal(map[string]interface{}{"path": ".env", "start_line": 1, "end_line": 1})
	res, err := NewRead().Run(context.Background(), env, args)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK || !strings.Contains(res.Text, security.DenyReadMessage) {
		t.Fatalf("got %+v", res)
	}
}
