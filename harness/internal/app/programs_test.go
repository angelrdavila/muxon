package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A desktop app has no console, so on Windows each program that starts without
// subproc.Command opens a window.
func TestProgramsStartThroughSubproc(t *testing.T) {
	t.Parallel()
	list := exec.Command("go", "list", "-deps", "-f", `{{if .Module}}{{if .Module.Main}}{{$dir := .Dir}}{{range .GoFiles}}{{$dir}}/{{.}}{{"\n"}}{{end}}{{end}}{{end}}`, ".")
	out, err := list.Output()
	if err != nil {
		t.Fatal(err)
	}
	direct := regexp.MustCompile(`\b(exec\.Command(Context)?|os\.StartProcess)\(`)
	files := strings.Fields(strings.ReplaceAll(string(out), " ", "\x00"))
	if len(files) < 50 {
		t.Fatalf("only %d files listed", len(files))
	}
	for _, name := range files {
		path := filepath.FromSlash(strings.ReplaceAll(name, "\x00", " "))
		if filepath.Base(path) == "command.go" && filepath.Base(filepath.Dir(path)) == "subproc" {
			continue
		}
		text, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if direct.Match(text) {
			t.Errorf("%s starts a program without subproc.Command", path)
		}
	}
}
