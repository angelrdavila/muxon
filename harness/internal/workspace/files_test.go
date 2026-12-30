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
		".muxon/state":        "x",

		".muxon/mockups/.gitignore":       "*",
		".muxon/mockups/zorp/index.html":  "x",
		".muxon/mockups/zorp/.gitignore":  "x",
		".muxon/mockups/zorp/out/a.bin":   "x",
		"web/.muxon/mockups/zorp/a.index": "source",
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
	got, want := slices.Sorted(maps.Keys(files)), []string{
		".gitignore", ".muxon/mockups/zorp/.gitignore", ".muxon/mockups/zorp/index.html", ".muxon/mockups/zorp/out/a.bin",
		"build/rules.zz", "web/.muxon/mockups/zorp/a.index",
	}
	if !slices.Equal(got, want) {
		t.Errorf("Files() = %q, want %q", got, want)
	}
}

func TestOnlyMockupsDontCountAsChanged(t *testing.T) {
	const page = ".muxon/mockups/zorp/index.html"
	for _, tt := range []struct {
		name  string
		paths []string
		want  bool
	}{
		{"a mock-up", []string{page}, false},
		{"two mock-ups", []string{page, ".muxon/mockups/other/index.html"}, false},
		{"a mock-up and another file", []string{page, "main.zz"}, true},
		{"another part of .muxon", []string{".muxon/rules.zz"}, true},
		{"a path that leads out of the folder", []string{".muxon/mockups/../../main.zz"}, true},
		{"not known what", nil, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ws, err := Open(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			ws.NoteMutation(tt.paths...)
			if ws.Changed() != tt.want || ws.Revision() != 1 {
				t.Errorf("Changed() = %t, Revision() = %d, want %t and 1", ws.Changed(), ws.Revision(), tt.want)
			}
			ws.NoteMutation(page)
			if ws.Changed() != tt.want || ws.Revision() != 2 {
				t.Errorf("after one more mock-up: Changed() = %t, Revision() = %d, want %t and 2", ws.Changed(), ws.Revision(), tt.want)
			}
		})
	}
}

func TestWritingAMockup(t *testing.T) {
	ws, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := ws.WriteFile(".muxon/mockups/zorp/index.html", []byte("<p>zorp")); err != nil {
		t.Fatal(err)
	}
	if ws.Changed() || ws.Revision() != 1 {
		t.Errorf("Changed() = %t, Revision() = %d, want false and 1", ws.Changed(), ws.Revision())
	}
	if text, err := os.ReadFile(filepath.Join(ws.Root(), ".muxon", "mockups", ".gitignore")); err != nil || string(text) != "*\n" {
		t.Errorf("ignore file = %q, %v, want all mock-ups kept out of commits", text, err)
	}

	if err := os.Mkdir(filepath.Join(ws.Root(), "src"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join("..", "..", "src"), filepath.Join(ws.Root(), ".muxon", "mockups", "out")); err != nil {
		t.Skipf("this system can't make links: %v", err)
	}
	if err := ws.WriteFile(".muxon/mockups/out/main.zz", []byte("zorp")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws.Root(), "src", "main.zz")); err != nil || !ws.Changed() {
		t.Errorf("Changed() = %t after a write to src through a link (%v)", ws.Changed(), err)
	}
}
