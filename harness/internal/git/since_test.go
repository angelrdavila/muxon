package git

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestChangedSinceInASubfolderAndWorktree(t *testing.T) {
	t.Parallel()
	ctx, top := context.Background(), t.TempDir()
	folder := filepath.Join(top, "app")
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", top, "-c", "user.name=z", "-c", "user.email=z@example.com"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(top, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := Head(ctx, top); err == nil {
		t.Error("Head() found a commit without a repository")
	}
	git("init", "-q")
	for _, name := range []string{"app/edited.zz", "app/gone.zz", "app/committed.zz", "outside.zz"} {
		write(name, "old\n")
	}
	git("add", "-A")
	git("commit", "-q", "-m", "first")
	base, err := Head(ctx, folder)
	if err != nil {
		t.Fatal(err)
	}
	write("app/committed.zz", "new\n")
	git("commit", "-q", "-a", "-m", "second")
	write("app/edited.zz", "new\n")
	write("app/ü new.zz", "new\n")
	write("outside.zz", "new\n")
	if err := os.Remove(filepath.Join(folder, "gone.zz")); err != nil {
		t.Fatal(err)
	}
	files, deleted, err := ChangedSince(ctx, folder, base)
	if want := []string{"committed.zz", "edited.zz", "ü new.zz"}; err != nil || !slices.Equal(files, want) || !slices.Equal(deleted, []string{"gone.zz"}) {
		t.Errorf("ChangedSince() = %q, %q, %v, want %q and gone.zz", files, deleted, err, want)
	}

	other := filepath.Join(t.TempDir(), "tree")
	git("worktree", "add", "-q", other)
	here, err := CommonFolder(ctx, folder)
	there, err2 := CommonFolder(ctx, other)
	if err != nil || err2 != nil || here != there {
		t.Errorf("CommonFolder() = %q, %v and %q, %v, want the same", here, err, there, err2)
	}
}
