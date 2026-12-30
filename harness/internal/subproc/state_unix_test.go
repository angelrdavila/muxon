//go:build unix

package subproc

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestStateSaysHowAProgramEnded(t *testing.T) {
	t.Parallel()
	for body, want := range map[string]string{
		"exit 0": "exit status 0", "exit 3": "exit status 3", "kill -9 $$": "signal: killed",
	} {
		dir, out := t.TempDir(), NewTail(1000)
		p, err := Start(script(t, "echo up\nwhile [ ! -e go ]; do sleep 0.02; done\n"+body+"\n"), Options{Dir: dir, Output: out})
		if err != nil {
			t.Fatal(err)
		}
		waitOutput(t, out, "up")
		if state := p.State(); state != nil {
			t.Errorf("State() = %s while the program runs, want nil", state)
		}
		if err := os.WriteFile(filepath.Join(dir, "go"), nil, 0o600); err != nil {
			t.Fatal(err)
		}
		<-p.Done()
		if state := p.State(); state.String() != want {
			t.Errorf("State() after %q = %s, want %s", body, state, want)
		}
		if err := p.Stop(); err != nil {
			t.Errorf("Stop() after the end = %v", err)
		}
	}
}

// TestNothingIsLeftAtTheEnd starts programs that refuse to end, and looks for them right
// after Done.
func TestNothingIsLeftAtTheEnd(t *testing.T) {
	t.Parallel()
	out := NewTail(1000)
	p, err := Start(script(t, "trap '' TERM\nfor i in 1 2 3 4 5; do sleep 60 & done\necho up\nexit 1\n"), Options{Output: out})
	if err != nil {
		t.Fatal(err)
	}
	<-p.Done()
	if err := syscall.Kill(-p.State().Pid(), 0); err == nil {
		t.Error("a program of the group is left")
	}
}

// TestLaunchedProgramOutlivesTheOthers ends programs in both ways, and then asks the
// launched one for an answer.
func TestLaunchedProgramOutlivesTheOthers(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	asked, answered := filepath.Join(dir, "asked"), filepath.Join(dir, "answered")
	if err := Launch(script(t, "while [ ! -e '"+asked+"' ]; do sleep 0.02; done\necho yes > '"+answered+"'\n"), 50*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	for _, body := range []string{"sleep 60 &\necho up\n", "echo up\nsleep 60\n"} {
		out := NewTail(1000)
		p, err := Start(script(t, body), Options{Output: out})
		if err != nil {
			t.Fatal(err)
		}
		waitOutput(t, out, "up")
		if err := p.Stop(); err != nil {
			t.Errorf("Stop() = %v", err)
		}
		<-p.Done()
	}
	if err := os.WriteFile(asked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for end := time.Now().Add(20 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(answered); err == nil {
			return
		}
		if time.Now().After(end) {
			t.Fatal("the launched program was ended too")
		}
	}
}

// stuckOutput keeps the end of a program from being noticed, as one that the system can't
// end does.
type stuckOutput struct{ reached, release chan struct{} }

func (s stuckOutput) Write(p []byte) (int, error) {
	close(s.reached)
	<-s.release
	return len(p), nil
}

func TestStopOfAProgramThatCannotBeStopped(t *testing.T) {
	t.Parallel()
	stuck := stuckOutput{reached: make(chan struct{}), release: make(chan struct{})}
	p, err := Start(script(t, "echo up\nsleep 60\n"), Options{Output: stuck})
	if err != nil {
		t.Fatal(err)
	}
	<-stuck.reached
	began := time.Now()
	if err := p.Stop(); err == nil {
		t.Error("Stop() = nil, want that the program did not end")
	}
	if took := time.Since(began); took > politeWait+stopWait+5*time.Second {
		t.Errorf("Stop() took %s", took)
	}
	if state := p.State(); state != nil {
		t.Errorf("State() = %s, want nil", state)
	}
	close(stuck.release)
	<-p.Done()
	if err := p.Stop(); err != nil {
		t.Errorf("Stop() after the end = %v", err)
	}
}
