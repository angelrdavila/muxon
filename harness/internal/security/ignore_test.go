package security

import (
	"os"
	"path/filepath"
	"testing"
)

func workspace(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestSkippedDirectories(t *testing.T) {
	tests := []struct {
		name  string
		files map[string]string
		dir   string
		want  bool
	}{
		{name: "build is source when the project ignores other things", files: map[string]string{".gitignore": "*.log\n"}, dir: "src/build", want: false},
		{name: "build is ignored by the project", files: map[string]string{".gitignore": "build/\n"}, dir: "src/build", want: true},
		{name: "build without any .gitignore", dir: "build", want: true},
		{name: "build shown by the user", files: map[string]string{".muxonignore": "!build\n"}, dir: "build", want: false},
		{name: "build shown by the user, with a slash", files: map[string]string{".muxonignore": "!build/\n"}, dir: "build", want: false},
		{name: "dependencies", files: map[string]string{".gitignore": "*.log\n"}, dir: "web/node_modules", want: true},
		{name: "vendor shown by the user", files: map[string]string{".muxonignore": "!vendor/\n"}, dir: "vendor", want: false},
		{name: "ignored in a subdirectory", files: map[string]string{".gitignore": "", "web/.gitignore": "/dist\n"}, dir: "web/dist", want: true},
		{name: "same name elsewhere", files: map[string]string{".gitignore": "", "web/.gitignore": "/dist\n"}, dir: "api/dist", want: false},
		{name: "git", files: map[string]string{".muxonignore": "!.git\n"}, dir: ".git", want: true},
		{name: "mock-ups of a project that ignores .muxon", files: map[string]string{".gitignore": ".muxon/\n"}, dir: ".muxon/mockups/build", want: false},
		{name: "mock-ups with an ignore file of their own", files: map[string]string{".muxon/mockups/.gitignore": "*\n"}, dir: ".muxon/mockups", want: false},
		{name: "the rest of .muxon", files: map[string]string{".gitignore": ".muxon/\n"}, dir: ".muxon/sessions", want: true},
		{name: "git in a mock-up", dir: ".muxon/mockups/zorp/.git", want: true},
		{name: "mock-ups of another folder", files: map[string]string{".gitignore": ".muxon/\n"}, dir: "web/.muxon/mockups", want: true},
		{name: "root", dir: ".", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rules, err := LoadIgnore(workspace(t, tt.files), NewPolicy())
			if err != nil {
				t.Fatal(err)
			}
			if got := rules.SkipDir(tt.dir); got != tt.want {
				t.Errorf("SkipDir(%s) = %t, want %t", tt.dir, got, tt.want)
			}
			if tt.dir == "." {
				return
			}
			if got := rules.SkipInSearchList(tt.dir + "/a.txt"); got != tt.want {
				t.Errorf("SkipInSearchList(%s/a.txt) = %t, want %t", tt.dir, got, tt.want)
			}
		})
	}
}

func TestSecretInAMockupStaysHidden(t *testing.T) {
	rules, err := LoadIgnore(t.TempDir(), NewPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if !rules.SkipInSearchList(".muxon/mockups/zorp/.env") {
		t.Error("search shows a secret file of a mock-up")
	}
}

func TestCountDirEntries(t *testing.T) {
	dir := workspace(t, map[string]string{"node_modules/pkg/a.js": "x"})
	if got := CountDirEntries(filepath.Join(dir, "node_modules")); got != 2 {
		t.Errorf("count = %d, want 2", got)
	}
}
