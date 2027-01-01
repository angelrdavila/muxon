//go:build unix

package subproc_test

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

func TestStartPassesFiles(t *testing.T) {
	in, commands, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	answers, out, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join(t.TempDir(), "echo.sh")
	if err := os.WriteFile(script, []byte("cat <&3 >&4"), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := subproc.Start([]string{"/bin/sh", script}, subproc.Options{Dir: t.TempDir(), Files: []*os.File{in, out}})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []*os.File{in, out} {
		if err := f.Close(); err != nil {
			t.Error(err)
		}
	}
	if _, err := io.WriteString(commands, "hello"); err != nil {
		t.Error(err)
	}
	if err := commands.Close(); err != nil {
		t.Error(err)
	}
	got, err := io.ReadAll(answers)
	if err != nil || string(got) != "hello" {
		t.Errorf("got %q, %v", got, err)
	}
	if err := answers.Close(); err != nil {
		t.Error(err)
	}
	<-p.Done()
	if state := p.State(); !state.Success() {
		t.Errorf("the program ended with %s", state)
	}
}
