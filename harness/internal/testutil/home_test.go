package testutil

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestWithoutPaths(t *testing.T) {
	t.Setenv("GOFLAGS", "-mod=mod")
	for range 2 {
		if err := WithoutPaths(); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := os.Getenv("GOFLAGS"), "-mod=mod -trimpath"; got != want {
		t.Errorf("GOFLAGS = %q, want %q", got, want)
	}
	var programs [2][]byte
	for i := range programs {
		dir := t.TempDir()
		for name, text := range map[string]string{
			"go.mod":       "module example.com/zorp\n\ngo 1.22\n",
			"zorp_test.go": "package zorp\n\nimport \"testing\"\n\nfunc TestZorp(t *testing.T) {}\n",
		} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		cmd := exec.Command("go", "test", "-c", "-o", "program", ".")
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		var err error
		if programs[i], err = os.ReadFile(filepath.Join(dir, "program")); err != nil {
			t.Fatal(err)
		}
	}
	if !bytes.Equal(programs[0], programs[1]) {
		t.Error("the same source in two folders gives two programs")
	}
}
