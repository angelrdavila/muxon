package impl

import (
	"strings"
	"testing"
)

func TestExport(t *testing.T) {
	t.Parallel()
	env := toolEnv(t, map[string]string{"zorp.md": "# Zorp", "old.docx": "old", "zorp.bin": "\x00\x01"})
	export := func(path, to string) (bool, string) {
		t.Helper()
		res := runToolArgs(t, NewExport(installedBrowser), env, map[string]any{"path": path, "to": to})
		return res.OK, res.Text
	}
	for range 2 {
		if ok, text := export("zorp.md", "docs/zorp.docx"); !ok || !strings.Contains(text, "wrote docs/zorp.docx (") {
			t.Fatalf("export = %t %s", ok, text)
		}
	}
	content, err := env.Workspace.ReadFile("docs/zorp.docx")
	if err != nil || !strings.HasPrefix(string(content), "PK") {
		t.Errorf("the Word file starts with %.8q, %v", content, err)
	}
	for _, tt := range []struct{ path, to, want string }{
		{"zorp.md", "old.docx", "already there"},
		{"zorp.md", "zorp.quux", ".pdf and .docx"},
		{"zorp.md", "../zorp.docx", ""},
		{"zorp.bin", "zorp.docx", "can't be exported"},
		{"gone.md", "gone.docx", "does not exist"},
		{"zorp.md", ".env", ""},
	} {
		if ok, text := export(tt.path, tt.to); ok || !strings.Contains(text, tt.want) {
			t.Errorf("export %s to %s = %t %s, want %q", tt.path, tt.to, ok, text, tt.want)
		}
	}
	if content, err := env.Workspace.ReadFile("old.docx"); err != nil || string(content) != "old" {
		t.Errorf("a file that was there starts with %.8q, %v", content, err)
	}
}
