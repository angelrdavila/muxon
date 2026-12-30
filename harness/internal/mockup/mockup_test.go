package mockup

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNamed(t *testing.T) {
	for rel, want := range map[string]bool{
		".muxon/mockups":                 true,
		".muxon/mockups/":                true,
		"./.muxon/mockups/zorp/a.html":   true,
		".muxon/mockups/../sessions/a":   false,
		".muxon/mockups2/a.html":         false,
		".muxon":                         false,
		".muxon/sessions/a":              false,
		"web/.muxon/mockups/zorp/a.html": false,
		"mockups/a.html":                 false,
	} {
		if got := Named(rel); got != want {
			t.Errorf("Named(%q) = %t, want %t", rel, got, want)
		}
	}
}

func makeDir(t *testing.T, parts ...string) string {
	t.Helper()
	dir := filepath.Join(parts...)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func link(t *testing.T, target, path string) {
	t.Helper()
	if err := os.Symlink(target, path); err != nil {
		t.Skipf("this system can't make links: %v", err)
	}
}

func TestContains(t *testing.T) {
	root := t.TempDir()
	dir := makeDir(t, root, ".muxon", "mockups", "zorp")
	makeDir(t, root, "src")
	for rel, want := range map[string]bool{
		".muxon/mockups/zorp/index.html":     true,
		".muxon/mockups/zorp":                true,
		".muxon/mockups/new/deep/index.html": true,
		".muxon/mockups/index.html":          true,
		".muxon/mockups":                     false,
		".muxon/mockups/../../src/a.zz":      false,
		".muxon/sessions/a":                  false,
		"src/a.zz":                           false,
		"../a.zz":                            false,
		"":                                   false,
	} {
		if got := Contains(root, rel); got != want {
			t.Errorf("Contains(%q) = %t, want %t", rel, got, want)
		}
	}
	if Contains(filepath.Join(root, "gone"), ".muxon/mockups/a.html") {
		t.Error("a workspace that is not there contains a mock-up")
	}

	link(t, filepath.Join("..", "..", "..", "src"), filepath.Join(dir, "out"))
	link(t, "gone", filepath.Join(dir, "broken"))
	link(t, dir, filepath.Join(root, ".muxon", "mockups", "same"))
	for rel, want := range map[string]bool{
		".muxon/mockups/zorp/out":            true,
		".muxon/mockups/zorp/out/a.zz":       false,
		".muxon/mockups/zorp/out/new/a.zz":   false,
		".muxon/mockups/zorp/broken/a.zz":    false,
		".muxon/mockups/same/index.html":     true,
		".muxon/mockups/same/out/index.html": false,
	} {
		if got := Contains(root, rel); got != want {
			t.Errorf("with links: Contains(%q) = %t, want %t", rel, got, want)
		}
	}
}

func TestFolderThatIsALinkIsNotTheFolder(t *testing.T) {
	root := t.TempDir()
	makeDir(t, root, "src")
	makeDir(t, root, ".muxon")
	link(t, filepath.Join("..", "src"), filepath.Join(root, ".muxon", "mockups"))
	if Contains(root, ".muxon/mockups/a.zz") {
		t.Error("a file of src counts as a mock-up")
	}
}

func TestWorkspaceBehindALink(t *testing.T) {
	root := t.TempDir()
	makeDir(t, root, ".muxon", "mockups")
	alias := filepath.Join(t.TempDir(), "alias")
	link(t, root, alias)
	if !Contains(alias, ".muxon/mockups/zorp/index.html") {
		t.Error("a mock-up of a workspace behind a link does not count")
	}
}

func TestKeepOutOfCommits(t *testing.T) {
	root := t.TempDir()
	if err := KeepOutOfCommits(root); err == nil {
		t.Error("no error without the folder")
	}
	makeDir(t, root, ".muxon", "mockups")
	path := filepath.Join(root, filepath.FromSlash(IgnoreFile))
	for _, text := range []string{"*\n", "# mine\n"} {
		if err := KeepOutOfCommits(root); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != text {
			t.Errorf("ignore file = %q, %v, want %q", got, err, text)
		}
		if err := os.WriteFile(path, []byte("# mine\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}
