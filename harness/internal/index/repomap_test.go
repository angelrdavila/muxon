package index

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestRepoMapRanksTestSymbol(t *testing.T) {
	dir := testutil.CopyFixture(t, "go-failing-test")
	pol := security.NewPolicy()
	ign, err := security.LoadIgnore(dir, pol)
	if err != nil {
		t.Fatal(err)
	}
	m, err := Build(dir, "fix TestSum failing", ign, pol)
	if err != nil {
		t.Fatal(err)
	}
	if first := lines(m)[0]; !strings.Contains(first, ":TestSum:") {
		t.Errorf("first symbol = %q, want TestSum", first)
	}
}

func TestRepoMapSkipsMuxonState(t *testing.T) {
	dir := testutil.CopyFixture(t, "go-failing-test")
	snapshot := filepath.Join(dir, ".muxon", "sessions", "s", "snapshots", "cp", "1", "sum.go")
	if err := os.MkdirAll(filepath.Dir(snapshot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snapshot, []byte("package x\n\nfunc Old() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	check := func(when string) {
		t.Helper()
		found := mapOf(t, dir, nil, nil)
		if len(found) == 0 {
			t.Fatalf("%s: no symbols", when)
		}
		for _, line := range found {
			if strings.HasPrefix(line, ".muxon/") {
				t.Errorf("%s: map lists %s", when, line)
			}
		}
	}
	check("fresh map")
	check("cached map")
}

func writeFiles(t *testing.T, files map[string]string) string {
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

// write writes a file and sets when it was modified.
func write(t *testing.T, path, content string, modified time.Time) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, modified, modified); err != nil {
		t.Fatal(err)
	}
}

// modified returns when a file was modified.
func modified(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

// lines returns path:name:line for each symbol of m, or only the path of a file without any,
// in the order of the map.
func lines(m *Map) []string {
	var out []string
	for _, f := range m.files {
		if len(f.symbols) == 0 {
			out = append(out, f.path)
		}
		for _, s := range f.symbols {
			out = append(out, fmt.Sprintf("%s:%s:%d", f.path, s.Name, s.Line))
		}
	}
	return out
}

// mapOf returns the lines of what LoadOrBuild finds, sorted.
func mapOf(t *testing.T, dir string, ign *security.IgnoreRules, pol *security.Policy) []string {
	t.Helper()
	m, err := LoadOrBuild(dir, "", ign, pol)
	if err != nil {
		t.Fatal(err)
	}
	return slices.Sorted(slices.Values(lines(m)))
}

func TestCacheReadsOnlyWhatChanged(t *testing.T) {
	t.Parallel()
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	tests := []struct {
		name   string
		change func(t *testing.T, dir string)
		want   []string
	}{
		{"nothing", func(*testing.T, string) {}, []string{"a.py:one:1", "b.quux:two:1", "notes.txt"}},
		{"changed file", func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "a.py"), "def changed():\n", time.Now().Add(time.Hour))
		}, []string{"a.py:changed:1", "b.quux:two:1", "notes.txt"}},
		{"same time and another size", func(t *testing.T, dir string) {
			path := filepath.Join(dir, "a.py")
			write(t, path, "def longer_name():\n", modified(t, path))
		}, []string{"a.py:longer_name:1", "b.quux:two:1", "notes.txt"}},
		{"added file with an old time", func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "added.rb"), "def moved_in\n", old)
		}, []string{"a.py:one:1", "added.rb:moved_in:1", "b.quux:two:1", "notes.txt"}},
		{"replacement with an older time", func(t *testing.T, dir string) {
			write(t, filepath.Join(dir, "a.py"), "def eno():\n", old)
		}, []string{"a.py:eno:1", "b.quux:two:1", "notes.txt"}},
		{"removed file", func(t *testing.T, dir string) {
			if err := os.Remove(filepath.Join(dir, "a.py")); err != nil {
				t.Fatal(err)
			}
		}, []string{"b.quux:two:1", "notes.txt"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := writeFiles(t, map[string]string{
				"a.py": "def one():\n", "b.quux": "def two\n", "notes.txt": "def x\n", "image.bin": "\x00 not text\n",
			})
			if got, want := mapOf(t, dir, nil, nil), tests[0].want; !slices.Equal(got, want) {
				t.Fatalf("first map = %q, want %q", got, want)
			}
			// New content that looks unchanged shows up only if the file is read again.
			for name, content := range map[string]string{"b.quux": "def new\n", "image.bin": "def bin2()\n"} {
				path := filepath.Join(dir, name)
				write(t, path, content, modified(t, path))
			}
			tt.change(t, dir)
			for _, when := range []string{"after the change", "from the new cache"} {
				if got := mapOf(t, dir, nil, nil); !slices.Equal(got, tt.want) {
					t.Errorf("map %s = %q, want %q", when, got, tt.want)
				}
			}
		})
	}
}

func TestCacheIsWrittenOnlyAfterAChange(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{"a.py": "def one():\n", "image.bin": "\x00"})
	mapOf(t, dir, nil, nil)
	cache := CachePath(dir)
	old := time.Date(2001, 2, 3, 4, 5, 6, 0, time.UTC)
	if err := os.Chtimes(cache, old, old); err != nil {
		t.Fatal(err)
	}
	mapOf(t, dir, nil, nil)
	if got := modified(t, cache); !got.Equal(old) {
		t.Errorf("the cache was written at %v although nothing changed", got)
	}
	if err := os.Remove(filepath.Join(dir, "image.bin")); err != nil {
		t.Fatal(err)
	}
	mapOf(t, dir, nil, nil)
	if modified(t, cache).Equal(old) {
		t.Error("the cache was not written after a file was removed")
	}
}

func TestUnusableCacheIsRebuilt(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{
		"first version":      `{"generated_at":"2026-01-01T00:00:00Z","symbols":[]}`,
		"previous version":   `{"version":2,"generated_at":"2026-01-01T00:00:00Z","symbols":[{"path":"a.py","name":"gone","line":1}]}`,
		"without names used": `{"version":3,"generated_at":"2026-01-01T00:00:00Z","files":{"a.py":{"modified":1,"size":1,"symbols":[{"name":"gone","line":1}]}}}`,
		"half a file":        `{"version":4,"files":{"a.py":{"modi`,
		"not JSON":           "\x00\x01",
		"empty":              "",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := writeFiles(t, map[string]string{"a.py": "def one():\n", ".muxon/index/repomap.json": content})
			if got, want := mapOf(t, dir, nil, nil), []string{"a.py:one:1"}; !slices.Equal(got, want) {
				t.Errorf("map = %q, want %q", got, want)
			}
			if got := loadCache(CachePath(dir)); len(got) != 1 {
				t.Errorf("new cache = %v, want one file", got)
			}
		})
	}
}

func TestMapWithoutAWritableCache(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{"a.py": "def one():\n", ".muxon/index": "a file where the folder should be"})
	if got, want := mapOf(t, dir, nil, nil), []string{"a.py:one:1"}; !slices.Equal(got, want) {
		t.Errorf("map = %q, want %q", got, want)
	}
}

func TestHiddenFilesDoNotComeBackFromTheCache(t *testing.T) {
	t.Parallel()
	dir := writeFiles(t, map[string]string{"a.py": "def one():\n", "b.py": "def two():\n", "id_rsa": "def key():\n"})
	if got := mapOf(t, dir, nil, nil); !slices.Contains(got, "b.py:two:1") || !slices.Contains(got, "id_rsa:key:1") {
		t.Fatalf("map without rules = %q, want every file", got)
	}
	write(t, filepath.Join(dir, ".gitignore"), "b.py\n", time.Now())
	pol := security.NewPolicy()
	ign, err := security.LoadIgnore(dir, pol)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := mapOf(t, dir, ign, pol), []string{"a.py:one:1"}; !slices.Equal(got, want) {
		t.Errorf("map = %q, want %q", got, want)
	}
}

func TestFailedReadIsNotCached(t *testing.T) {
	t.Parallel()
	missing := sourceFile{abs: filepath.Join(t.TempDir(), "a.py"), rel: "a.py", modified: 2, size: 1}
	entries, changed := readFiles([]sourceFile{missing}, nil)
	if len(entries) != 0 || changed {
		t.Errorf("without a cache: entries %v, changed %v, want none", entries, changed)
	}
	before := map[string]cachedFile{"a.py": {Modified: 1, Size: 1, Symbols: []Symbol{{Path: "a.py", Name: "one", Line: 1}}}}
	if entries, changed = readFiles([]sourceFile{missing}, before); len(entries) != 0 || !changed {
		t.Errorf("with an older entry: entries %v, changed %v, want the entry dropped", entries, changed)
	}
}
