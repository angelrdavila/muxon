package workspace

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFilesFollowsTheProjectsIgnoreRules(t *testing.T) {
	ws, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		".gitignore":          "out/\n",
		"out/a.bin":           "x",
		"build/rules.zz":      "source",
		"node_modules/a/i.js": "x",
		".muxon/index/a.json": "x",
	} {
		path := filepath.Join(ws.Root(), filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := ws.Files()
	if err != nil {
		t.Fatal(err)
	}
	got, want := slices.Sorted(maps.Keys(files)), []string{".gitignore", "build/rules.zz"}
	if !slices.Equal(got, want) {
		t.Errorf("Files() = %q, want %q", got, want)
	}
}
