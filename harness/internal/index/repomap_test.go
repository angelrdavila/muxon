package index

import (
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
	syms, err := Build(dir, "fix TestSum failing", ign, pol)
	if err != nil {
		t.Fatal(err)
	}
	if len(syms) == 0 {
		t.Fatal("no symbols")
	}
	top := syms[0]
	if !strings.Contains(top.Path, "test") && top.Name != "TestSum" {
		found := false
		for _, s := range syms[:3] {
			if s.Name == "TestSum" {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("TestSum not in top symbols: %+v", syms[:5])
		}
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
		syms, err := LoadOrBuild(dir, "", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		if len(syms) == 0 {
			t.Fatalf("%s: no symbols", when)
		}
		for _, s := range syms {
			if strings.HasPrefix(s.Path, ".muxon/") {
				t.Errorf("%s: map lists %s", when, s.Path)
			}
		}
	}
	check("fresh map")

	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(snapshot, later, later); err != nil {
		t.Fatal(err)
	}
	files, err := listFiles(dir, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := loadCache(CachePath(dir), files); !ok {
		t.Error("a new snapshot made the cache stale")
	}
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

func TestCacheFollowsFilesInAnyLanguage(t *testing.T) {
	dir := writeFiles(t, map[string]string{"a.py": "def one():\n", "b.rb": "def two\n"})
	names := func() []string {
		syms, err := LoadOrBuild(dir, "", nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range syms {
			out = append(out, s.Name)
		}
		slices.Sort(out)
		return out
	}
	if got := names(); !slices.Equal(got, []string{"one", "two"}) {
		t.Fatalf("names = %q", got)
	}
	changed := filepath.Join(dir, "a.py")
	if err := os.WriteFile(changed, []byte("def three():\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(changed, later, later); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "b.rb")); err != nil {
		t.Fatal(err)
	}
	if got := names(); !slices.Equal(got, []string{"three"}) {
		t.Fatalf("names after a change = %q, want only three", got)
	}
}

func TestCacheFromOlderVersionIsRebuilt(t *testing.T) {
	dir := writeFiles(t, map[string]string{"a.py": "def one():\n"})
	cache := CachePath(dir)
	if err := os.MkdirAll(filepath.Dir(cache), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cache, []byte(`{"generated_at":"2026-01-01T00:00:00Z","symbols":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	syms, err := LoadOrBuild(dir, "", nil, nil)
	if err != nil || len(syms) != 1 || syms[0].Name != "one" {
		t.Fatalf("symbols = %+v, error %v", syms, err)
	}
}
