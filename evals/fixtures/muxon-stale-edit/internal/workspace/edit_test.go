package workspace

import "testing"

func TestEditTwiceWithoutReading(t *testing.T) {
	ws := openWithFile(t, "a.txt", "one\n")
	ws.NoteReadRange("a.txt", []byte("one\n"), 1, 1)
	for _, content := range []string{"two\n", "three\n"} {
		if err := ws.CheckFresh("a.txt"); err != nil {
			t.Fatalf("CheckFresh before writing %q: %v", content, err)
		}
		if err := ws.WriteFile("a.txt", []byte(content)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReadingAnEditKeepsItChanged(t *testing.T) {
	ws := openWithFile(t, "a.txt", "one\n")
	ws.NoteRead("a.txt", []byte("one\n"))
	if err := ws.WriteFile("a.txt", []byte("two\n")); err != nil {
		t.Fatal(err)
	}
	ws.NoteRead("a.txt", []byte("two\n"))
	if !ws.Changed() {
		t.Fatal("Changed() = false after an edit was read back, want true")
	}
}

func openWithFile(t *testing.T, name, content string) *Workspace {
	t.Helper()
	dir := t.TempDir()
	seed, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := seed.WriteFile(name, []byte(content)); err != nil {
		t.Fatal(err)
	}
	ws, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}
