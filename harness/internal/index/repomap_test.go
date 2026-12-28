package index

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

func TestRepoMapRanksTestSymbol(t *testing.T) {
	dir := testutil.CopyFixture(t, "go-failing-test")
	pol := security.NewPolicy()
	ign, err := security.LoadIgnore(dir, pol)
	if err != nil {
		t.Fatal(err)
	}
	syms, err := BuildGoRepoMap(dir, "fix TestSum failing", ign, pol)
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

	if err := saveCache(CachePath(dir), []Symbol{{Path: ".muxon/sessions/s/sum.go", Name: "Old", Line: 3}}); err != nil {
		t.Fatal(err)
	}
	check("cache from an older version")

	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(snapshot, later, later); err != nil {
		t.Fatal(err)
	}
	if _, ok := loadCache(CachePath(dir), dir); !ok {
		t.Error("a new snapshot made the cache stale")
	}
}
