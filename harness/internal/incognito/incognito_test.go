package incognito

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const testID = "20260102T030405Z-abcdef"

// places sets a muxon home and a folder for temporary files of its own.
func places(t *testing.T) (home, temp string) {
	t.Helper()
	home, temp = t.TempDir(), t.TempDir()
	t.Setenv("MUXON_HOME", home)
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	temp, err := filepath.EvalSymlinks(temp)
	if err != nil {
		t.Fatal(err)
	}
	return home, temp
}

func newFolder(t *testing.T) *Folder {
	t.Helper()
	f, err := New(testID)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

// crash leaves the folder and the record of a chat as a program does that was ended.
func crash(t *testing.T, f *Folder) (record string) {
	t.Helper()
	record = f.record.Name()
	if err := f.record.Close(); err != nil {
		t.Fatal(err)
	}
	change(-1)
	return record
}

func sweepNow(t *testing.T) {
	t.Helper()
	if err := Sweep(); err != nil {
		t.Fatal(err)
	}
}

// linkTo makes a link to a folder, also where a user may not make symbolic links.
func linkTo(t *testing.T, target, path string) {
	t.Helper()
	err := os.Symlink(target, path)
	if err != nil && runtime.GOOS == "windows" {
		err = exec.Command("cmd", "/c", "mklink", "/J", path, target).Run()
	}
	if err != nil {
		t.Skip("no link can be made here:", err)
	}
}

func TestHomeOfAChat(t *testing.T) {
	_, temp := places(t)
	f := newFolder(t)
	defer func() { _ = f.Delete() }()
	if filepath.Dir(filepath.Dir(f.Files())) != temp || f.Check() != nil {
		t.Errorf("the files are in %s, %v", f.Files(), f.Check())
	}
	own := filepath.Join(filepath.Dir(f.Files()), homeName)
	for _, in := range []string{f.Files(), filepath.Join(f.Files(), "deep", "gone")} {
		if got, err := Home(in); got != own || err != nil {
			t.Errorf("Home(%s) = %q, %v", in, got, err)
		}
		if got, err := Temp(in); got != own || err != nil {
			t.Errorf("Temp(%s) = %q, %v", in, got, err)
		}
	}
}

func TestHomeOfOtherFolders(t *testing.T) {
	home, temp := places(t)
	f := newFolder(t)
	defer func() { _ = f.Delete() }()
	for _, in := range []string{"", temp, filepath.Join(temp, prefix+"project"), filepath.Join(temp, "x"+filepath.Base(filepath.Dir(f.Files())))} {
		if got, err := Home(in); got != home || err != nil || Of(in) != "" {
			t.Errorf("Home(%q) = %q, %v", in, got, err)
		}
		if got, err := Temp(in); got != "" || err != nil {
			t.Errorf("Temp(%q) = %q, %v", in, got, err)
		}
	}
}

func TestHomeAfterTheEnd(t *testing.T) {
	places(t)
	f := newFolder(t)
	if err := f.Delete(); err != nil {
		t.Fatal(err)
	}
	if _, err := Home(f.Files()); !errors.Is(err, ErrOver) {
		t.Errorf("after the end, Home() = %v", err)
	}
	if exists(filepath.Dir(f.Files())) || exists(f.record.Name()) {
		t.Error("something is left")
	}
}

func TestNewRefusesOtherNames(t *testing.T) {
	places(t)
	if _, err := New("../x"); err == nil {
		t.Error("a chat with any name is made")
	}
}

func TestDeleteFollowsNoLink(t *testing.T) {
	places(t)
	other := t.TempDir()
	write(t, filepath.Join(other, "keep.txt"), "keep")
	f := newFolder(t)
	linkTo(t, other, filepath.Join(f.Files(), "link"))
	if err := f.Delete(); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(other, "keep.txt")) || exists(filepath.Dir(f.Files())) {
		t.Error("a link was followed, or the chat is still there")
	}
}

func TestDeleteLeavesAnotherFolder(t *testing.T) {
	places(t)
	other := t.TempDir()
	write(t, filepath.Join(other, "keep.txt"), "keep")
	f := newFolder(t)
	root := filepath.Dir(f.Files())
	if err := os.Rename(root, root+"-moved"); err != nil {
		t.Fatal(err)
	}
	linkTo(t, other, root)
	if f.Check() == nil {
		t.Error("a link counts as the folder of the chat")
	}
	if err := f.Delete(); err == nil {
		t.Error("a folder that muxon did not make was deleted")
	}
	sweepNow(t)
	if !exists(filepath.Join(other, "keep.txt")) || !exists(root) {
		t.Error("the other folder or the link to it is gone")
	}
}

func TestSweepAfterACrash(t *testing.T) {
	places(t)
	other := t.TempDir()
	write(t, filepath.Join(other, "keep.txt"), "keep")
	f := newFolder(t)
	write(t, filepath.Join(f.Files(), "secret.txt"), "secret")
	linkTo(t, other, filepath.Join(f.Files(), "link"))
	sweepNow(t)
	if !exists(filepath.Join(f.Files(), "secret.txt")) {
		t.Fatal("an open chat was deleted")
	}
	record := crash(t, f)
	sweepNow(t)
	if exists(filepath.Dir(f.Files())) || exists(record) {
		t.Error("what a crash left is still there")
	}
	if !exists(filepath.Join(other, "keep.txt")) {
		t.Error("a link was followed")
	}
}

func TestSweepLeavesWhatMuxonDidNotMake(t *testing.T) {
	for _, name := range []string{"without proof", "another proof", "another name", "a file", "nested"} {
		t.Run(name, func(t *testing.T) {
			_, temp := places(t)
			f := newFolder(t)
			root, record := filepath.Dir(f.Files()), crash(t, f)
			keep := filepath.Join(f.Files(), "keep.txt")
			write(t, keep, "keep")
			owner := filepath.Join(root, ownerName)
			switch name {
			case "without proof":
				if err := os.Remove(owner); err != nil {
					t.Fatal(err)
				}
			case "another proof":
				write(t, owner, `{"folder":"`+filepath.ToSlash(root)+`","token":"other"}`)
			case "another name":
				keep = filepath.Join(temp, "project", "keep.txt")
				if err := os.Mkdir(filepath.Dir(keep), 0o700); err != nil {
					t.Fatal(err)
				}
				write(t, keep, "keep")
				writeRecord(t, record, filepath.Dir(keep))
			case "a file":
				if err := os.RemoveAll(root); err != nil {
					t.Fatal(err)
				}
				keep = root
				write(t, keep, "keep")
			case "nested":
				writeRecord(t, record, filepath.Join(root, "files", prefix+testID))
			}
			sweepNow(t)
			if !exists(keep) || exists(record) {
				t.Errorf("the file is there: %t, and the record: %t", exists(keep), exists(record))
			}
		})
	}
}

func writeRecord(t *testing.T, path, folder string) {
	t.Helper()
	content, err := json.Marshal(record{Folder: folder, Token: "x"})
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(content))
}

func TestLogLeavesOutDetails(t *testing.T) {
	places(t)
	var out bytes.Buffer
	log := slog.New(LogHandler(slog.NewTextHandler(&out, nil)))
	child := log.With("name", "marker").WithGroup("g")
	var told []bool
	OnChange(func(active bool) {
		log.Info("changed")
		told = append(told, active)
	})
	f := newFolder(t)
	log.Error("it failed", "err", "marker")
	child.Warn("also this")
	if got := out.String(); strings.Contains(got, "marker") || !strings.Contains(got, "it failed") || !strings.Contains(got, "also this") {
		t.Errorf("the log has %q", got)
	}
	if err := f.Delete(); err != nil {
		t.Fatal(err)
	}
	child.Warn("later", "b", 1)
	if got := out.String(); !strings.Contains(got, "name=marker") || !strings.Contains(got, "g.b=1") {
		t.Errorf("the log has %q", got)
	}
	if len(told) != 2 || !told[0] || told[1] || Active() {
		t.Errorf("the changes are %v", told)
	}
}

// TestChattingProgram is what another muxon does in [TestSweepLeavesAnotherProgramAlone].
func TestChattingProgram(t *testing.T) {
	if os.Getenv("MUXON_TEST_CHATTING") == "" {
		t.Skip("only for another test")
	}
	f, err := New(testID)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(f.Files(), "secret.txt"), "secret")
	_, _ = os.Stdout.WriteString("ready\n")
	select {}
}

func TestSweepLeavesAnotherProgramAlone(t *testing.T) {
	_, temp := places(t)
	cmd := exec.Command(os.Args[0], "-test.run=^TestChattingProgram$") //nolint:gosec // G702: this test program itself
	cmd.Env = append(os.Environ(), "MUXON_TEST_CHATTING=1")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill() })
	line := make([]byte, len("ready"))
	if _, err := io.ReadFull(out, line); err != nil || string(line) != "ready" {
		t.Fatalf("the other program says %q, %v", line, err)
	}
	root := filepath.Join(temp, prefix+testID)
	sweepNow(t)
	if !exists(filepath.Join(root, filesName, "secret.txt")) {
		t.Fatal("the chat of a running program was deleted")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	sweepNow(t)
	if exists(root) {
		t.Error("what the program left is still there")
	}
}
