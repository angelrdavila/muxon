package claims

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

const (
	folderKey = "MUXON_TEST_CLAIM_FOLDER"
	holdKey   = "MUXON_TEST_CLAIM_HOLD"
)

func TestMain(m *testing.M) { testutil.RunWithTempHome(m) }

// TestClaimingProgram is another muxon program: it opens session "far" and works in it until
// its input ends or it is killed.
func TestClaimingProgram(t *testing.T) {
	folder := os.Getenv(folderKey)
	if folder == "" {
		t.Skip("only runs as a subprocess")
	}
	t.Setenv("MUXON_HOME", os.Getenv(holdKey))
	if _, err := Open(folder, "far"); err != nil {
		t.Fatal(err)
	}
	if _, err := Work(Claim{Folder: folder, Session: "far", Title: "Far away"}, false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stdout.WriteString("held\n"); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// home gives the test claims of its own.
func home(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("MUXON_HOME", dir)
	return dir
}

func work(t *testing.T, folder, title string) *Held {
	t.Helper()
	held, err := Work(Claim{Folder: folder, Session: title, Title: title}, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(held.Release)
	return held
}

func expectBusy(t *testing.T, folder, title string, elsewhere bool) {
	t.Helper()
	held, err := Work(Claim{Folder: folder, Session: "x"}, false)
	busy, ok := errors.AsType[*BusyError](err)
	if !ok || held != nil || busy.By.Title != title || busy.Elsewhere != elsewhere || !strings.Contains(busy.Error(), title) {
		held.Release()
		t.Errorf("Work(%s) = %v, %v; want it busy with %q", folder, held, err, title)
	}
}

func TestWork(t *testing.T) {
	claims := filepath.Join(home(t), "claims")
	folder, other := t.TempDir(), t.TempDir()
	first := work(t, folder, "First")
	expectBusy(t, folder, "First", false)
	expectBusy(t, folder+string(filepath.Separator)+".", "First", false)
	work(t, other, "Second").Release()

	shared, err := Work(Claim{Folder: folder, Session: "s", Title: "Shared"}, true)
	if busy, ok := errors.AsType[*BusyError](err); !ok || busy.By.Title != "First" || shared == nil {
		t.Fatalf("Work() that shares = %v, %v", shared, err)
	}
	first.Release()
	first.Release()
	expectBusy(t, folder, "Shared", false)
	shared.Release()
	work(t, folder, "Third").Release()
	if entries, err := os.ReadDir(claims); err != nil || len(entries) != 1 || entries[0].Name() != turnName {
		t.Errorf("claims are left: %v, %v", entries, err)
	}
}

func TestOpen(t *testing.T) {
	home(t)
	folder := t.TempDir()
	held, err := Open(folder, "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Open(folder, "1"); !errors.Is(err, ErrOpen) {
		t.Errorf("a second Open() = %v, want %v", err, ErrOpen)
	}
	work(t, folder, "1")
	for _, claim := range []Claim{{Folder: folder, Session: "2"}, {Folder: t.TempDir(), Session: "1"}} {
		another, err := Open(claim.Folder, claim.Session)
		if err != nil {
			t.Errorf("Open(%+v) = %v", claim, err)
		}
		another.Release()
	}
	held.Release()
	again, err := Open(folder, "1")
	if err != nil {
		t.Errorf("after the release, Open() = %v", err)
	}
	again.Release()
}

func TestClaimsOfAnotherProgram(t *testing.T) {
	claims := filepath.Join(home(t), "claims")
	folder := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestClaimingProgram$")
	cmd.Env = append(os.Environ(), folderKey+"="+folder, holdKey+"="+os.Getenv("MUXON_HOME"))
	if _, err := cmd.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if line, err := bufio.NewReader(out).ReadString('\n'); line != "held\n" {
		t.Fatalf("the program said %q, %v", line, err)
	}
	expectBusy(t, folder, "Far away", true)
	if _, err := Open(folder, "far"); !errors.Is(err, ErrOpen) {
		t.Errorf("Open() = %v, want %v", err, ErrOpen)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	work(t, folder, "Near").Release()
	held, err := Open(folder, "far")
	if err != nil {
		t.Errorf("after the program was killed, Open() = %v", err)
	}
	held.Release()
	if entries, err := os.ReadDir(claims); err != nil || len(entries) != 1 {
		t.Errorf("claims are left: %v, %v", entries, err)
	}
}

func TestClaimsWithoutAHomeFolder(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUXON_HOME", file)
	folder := t.TempDir()
	held := work(t, folder, "First")
	expectBusy(t, folder, "First", false)
	held.Release()
	work(t, folder, "Second")
}

func TestABrokenClaimIsLeftOut(t *testing.T) {
	claims := filepath.Join(home(t), "claims")
	folder := t.TempDir()
	first := work(t, folder, "First")
	if err := os.WriteFile(filepath.Join(claims, "old"+extension), []byte("zorp"), 0o600); err != nil {
		t.Fatal(err)
	}
	expectBusy(t, folder, "First", false)
	first.Release()
	work(t, folder, "Second")
}

func TestOverlap(t *testing.T) {
	t.Parallel()
	top := t.TempDir()
	mkdir := func(names ...string) string {
		dir := filepath.Join(append([]string{top}, names...)...)
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	mkdir("app", ".git")
	mkdir("app", "vendored", ".git")
	app, part, vendored, inVendored := mkdir("app"), mkdir("app", "part", "deep"), mkdir("app", "vendored"), mkdir("app", "vendored", "deep")
	tree, plain, inPlain, sibling := mkdir("app", ".trees", "one"), mkdir("plain"), mkdir("plain", "deep"), mkdir("application")
	if err := os.WriteFile(filepath.Join(tree, ".git"), []byte("gitdir: elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, a, b string
		want       bool
	}{
		{"the same", app, app, true},
		{"by another name", app, filepath.Join(part, "..", ".."), true},
		{"a part of a repository", app, part, true},
		{"a part of a plain folder", plain, inPlain, true},
		{"a repository in a repository", app, vendored, false},
		{"a part of a repository in a repository", app, inVendored, false},
		{"a worktree in its repository", app, tree, false},
		{"a repository in a plain folder", top, app, false},
		{"beside each other", app, plain, false},
		{"names that start alike", app, sibling, false},
		{"a folder that is gone", filepath.Join(top, "gone"), app, false},
	} {
		if Overlap(tt.a, tt.b) != tt.want || Overlap(tt.b, tt.a) != tt.want {
			t.Errorf("%s: Overlap() = %t and %t, want %t", tt.name, Overlap(tt.a, tt.b), Overlap(tt.b, tt.a), tt.want)
		}
	}
	link := filepath.Join(top, "link")
	if err := os.Symlink(part, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if !Overlap(app, link) {
		t.Error("a link into the folder does not overlap with it")
	}
}

func TestClear(t *testing.T) {
	home(t)
	folder, other := t.TempDir(), t.TempDir()
	opened, err := Open(folder, "1")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Clear(folder); !errors.Is(err, ErrInUse) {
		t.Errorf("while a session is open: %v", err)
	}
	held := work(t, folder, "Zorp")
	opened.Release()
	if _, err := Clear(folder); !strings.Contains(fmt.Sprint(err), "Zorp") {
		t.Errorf("while a session works: %v", err)
	}
	cleared, err := Clear(other)
	if err != nil {
		t.Fatal(err)
	}
	defer cleared.Release()
	if _, err := Work(Claim{Folder: other, Session: "2"}, false); err == nil {
		t.Error("a session works in a folder that is being deleted")
	}
	held.Release()
	again, err := Clear(folder)
	if err != nil {
		t.Errorf("after the sessions: %v", err)
	}
	again.Release()
}
