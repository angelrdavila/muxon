package recent

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func list(t *testing.T) []string {
	t.Helper()
	folders, err := Projects()
	if err != nil {
		t.Fatal(err)
	}
	return folders
}

func add(t *testing.T, folders ...string) {
	t.Helper()
	for _, folder := range folders {
		if err := Add(folder); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProjects(t *testing.T) {
	home := filepath.Join(t.TempDir(), "new", "home")
	t.Setenv("MUXON_HOME", home)
	if got := list(t); len(got) != 0 {
		t.Errorf("at the start: %v", got)
	}
	real := t.TempDir()
	add(t, "a", real, "b", filepath.Join(real, "."), "a")
	if got, want := list(t), []string{"a", real, "b"}; !slices.Equal(got, want) {
		t.Errorf("after opening: %v, want %v", got, want)
	}
	if err := Remove(real); err != nil {
		t.Fatal(err)
	}
	if got, want := list(t), []string{"a", "b"}; !slices.Equal(got, want) {
		t.Errorf("after removing: %v, want %v", got, want)
	}
	for i := range 30 {
		add(t, strconv.Itoa(i))
	}
	if got := list(t); len(got) != most || got[0] != "29" {
		t.Errorf("after many: %v", got)
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 1 {
		t.Errorf("files left behind: %v, %v", entries, err)
	}
}

func TestDamagedFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	if err := os.WriteFile(filepath.Join(home, fileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Projects(); err == nil {
		t.Error("no error for a damaged file")
	}
	add(t, "a")
	if got := list(t); !slices.Equal(got, []string{"a"}) {
		t.Errorf("after a damaged file: %v", got)
	}
}
