package files

import (
	"errors"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestJunctions uses links between folders that every user of Windows may make.
func TestJunctions(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	write(t, outside, "secret", "zorp")
	p, root := project(t, map[string]string{"real/file": "inside"})
	junction := func(name, target string) {
		t.Helper()
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", name, target).CombinedOutput(); err != nil {
			t.Fatalf("make a junction: %v: %s", err, out)
		}
	}
	junction(filepath.Join(root, "in"), filepath.Join(root, "real"))
	junction(filepath.Join(root, "out"), outside)
	top := read(t, p, ".")
	if got := entry(t, top, "in"); !got.Folder || got.Blocked != nil {
		t.Errorf("a junction in the project: %+v", got)
	}
	if got := entry(t, top, "out"); got.Folder || !errors.Is(got.Blocked, ErrOutside) {
		t.Errorf("a junction out of the project: %+v", got)
	}
	if file, err := p.File("in/file"); err != nil || file.Text != "inside" {
		t.Errorf("through a junction: %+v, %v", file, err)
	}
	above := filepath.Join(t.TempDir(), "project")
	junction(above, root)
	if file, err := In(above).File("real/file"); err != nil || file.Text != "inside" {
		t.Errorf("a project that is a junction: %+v, %v", file, err)
	}
}
