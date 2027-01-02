package reach

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

var errAway = errors.New("the network path was not found")

// drive answers for folders below root only when the test says so.
type drive struct {
	root   string
	answer chan error
	asked  atomic.Int32
}

func (d *drive) stat(name string) (fs.FileInfo, error) {
	if !strings.HasPrefix(name, d.root) {
		return os.Stat(name)
	}
	d.asked.Add(1)
	if err := <-d.answer; err != nil {
		return nil, err
	}
	return os.Stat(name)
}

func look(t *testing.T, m *memory, folders ...string) {
	t.Helper()
	for _, folder := range folders {
		if _, err := m.look(t.Context(), folder); err != nil {
			t.Fatal(err)
		}
	}
}

func TestSame(t *testing.T) {
	t.Parallel()
	folder, other := t.TempDir(), t.TempDir()
	named := filepath.Join(folder, "Zorp")
	if err := os.Mkdir(named, 0o700); err != nil {
		t.Fatal(err)
	}
	names := map[string]string{
		"itself":      named,
		"with a dot":  named + string(filepath.Separator) + ".",
		"letter case": filepath.Join(folder, "zORP"),
		"a link":      filepath.Join(other, "link"),
		"a parent":    folder,
		"elsewhere":   other,
		"gone":        filepath.Join(other, "gone"),
	}
	if err := os.Symlink(named, names["a link"]); err != nil {
		t.Logf("no links here: %v", err)
	}
	for what, name := range names {
		m := newMemory(os.Stat)
		look(t, m, named, name)
		want := name == named
		a, errA := os.Stat(named)
		b, errB := os.Stat(name)
		if errA == nil && errB == nil {
			want = os.SameFile(a, b)
		}
		if got := m.same(named, name); got != want || m.same(name, named) != want {
			t.Errorf("%s: same() = %t, want %t as the system says", what, got, want)
		}
	}
	m := newMemory(os.Stat)
	if m.same(folder, other) || !m.same(folder, folder) {
		t.Error("folders that nobody looked at are only the same by name")
	}
}

func TestADriveThatComesBack(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	folder, alias := filepath.Join(root, "project"), filepath.Join(root, "project")+filepath.FromSlash("/../project")
	if err := os.MkdirAll(filepath.Join(folder, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	d := &drive{root: root, answer: make(chan error, 4)}
	m := newMemory(d.stat)
	d.answer <- nil
	d.answer <- nil
	look(t, m, folder, alias)
	if got, known := m.last(folder); !known || !got.Usable() || !got.Repository {
		t.Fatalf("at first: %+v, %t", got, known)
	}
	d.answer <- errAway
	look(t, m, folder)
	got, known := m.last(folder)
	if !known || got.Usable() || got.Missing || !errors.Is(got.Err, errAway) || !got.Repository {
		t.Errorf("while it is away: %+v, %t", got, known)
	}
	if !m.same(folder, alias) {
		t.Error("the drive is away, and muxon forgot which folder that is")
	}
	d.answer <- nil
	look(t, m, folder)
	if got, _ := m.last(folder); !got.Usable() {
		t.Errorf("when it is back: %+v", got)
	}
}

func TestAFolderThatIsGone(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	folder, other := filepath.Join(root, "project"), filepath.Join(root, "other")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	m := newMemory(os.Stat)
	look(t, m, folder)
	if err := os.Rename(folder, other); err != nil {
		t.Fatal(err)
	}
	look(t, m, folder, other)
	if got, _ := m.last(folder); !got.Missing || got.Usable() {
		t.Errorf("a folder that is gone: %+v", got)
	}
	if m.same(folder, other) {
		t.Error("the folder has a new name, but the old one still counts")
	}
}

func TestLooksShareACheck(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		d := &drive{root: "away", answer: make(chan error)}
		m := newMemory(d.stat)
		for range 5 {
			ctx, cancel := context.WithTimeout(t.Context(), time.Millisecond)
			if _, err := m.look(ctx, "away"); !errors.Is(err, context.DeadlineExceeded) {
				t.Errorf("look() = %v", err)
			}
			cancel()
		}
		if asked := d.asked.Load(); asked != 1 {
			t.Errorf("the drive was asked %d times at once", asked)
		}
		if got, known := m.last("away"); known || got.Late {
			t.Errorf("before the patience ends: %+v, %t", got, known)
		}
		time.Sleep(Patience)
		if got, known := m.last("away"); known || !got.Late || got.Usable() {
			t.Errorf("after the patience ends: %+v, %t", got, known)
		}
		here := t.Context()
		if _, err := m.look(here, "."); err != nil {
			t.Errorf("another folder waits too: %v", err)
		}
		d.answer <- errAway
		synctest.Wait()
		if got, known := m.last("away"); !known || got.Late || !errors.Is(got.Err, errAway) {
			t.Errorf("after the answer: %+v, %t", got, known)
		}
	})
}

func TestResolvedBeforeTheDriveAnswers(t *testing.T) {
	t.Parallel()
	root, here := t.TempDir(), t.TempDir()
	real, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	target, link := filepath.Join(real, "gone"), filepath.Join(here, "link")
	if err := os.Symlink(target, link); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("links need a privilege here: %v", err)
		}
		t.Fatal(err)
	}
	folder := filepath.Join(link, "project")
	d := &drive{root: link, answer: make(chan error)}
	m := newMemory(d.stat)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.look(ctx, folder); err == nil {
		t.Fatal("the drive answered")
	}
	want := filepath.Join(target, "project")
	for end := time.Now().Add(10 * time.Second); m.resolved(folder) != want; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("resolved() = %s, want %s", m.resolved(folder), want)
		}
	}
	d.answer <- errAway
}

func TestRememberedPath(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	folder, before := filepath.Join(root, "project"), filepath.Join(root, "before")
	d := &drive{root: root, answer: make(chan error, 1)}
	m := newMemory(d.stat)
	m.remember(folder, before)
	if _, known := m.last(folder); known {
		t.Error("nobody looked at the folder, but it is known")
	}
	d.answer <- errAway
	look(t, m, folder)
	if got := m.resolved(folder); got != before {
		t.Errorf("while it is away: %s, want %s", got, before)
	}
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(folder)
	if err != nil {
		t.Fatal(err)
	}
	d.answer <- nil
	look(t, m, folder)
	m.remember(folder, before)
	if got := m.resolved(folder); got != want {
		t.Errorf("once it answers: %s, want %s", got, want)
	}
}

func TestInRepository(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	inner := filepath.Join(root, "a", "b")
	if err := os.MkdirAll(inner, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !InRepository(inner) || !InRepository(root) || InRepository(filepath.Join(root, "gone")) {
		t.Errorf("InRepository() = %t, %t and %t", InRepository(inner), InRepository(root), InRepository(filepath.Join(root, "gone")))
	}
}
