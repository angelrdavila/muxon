package subproc_test

import (
	"context"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

func start(t *testing.T, steps ...string) (*subproc.Process, *subproc.Tail) {
	t.Helper()
	output := subproc.NewTail(64 << 10)
	p, err := subproc.Start(testutil.Program(t, steps...), subproc.Options{Dir: t.TempDir(), Output: output})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Stop(); err != nil {
			t.Error(err)
		}
	})
	return p, output
}

func waitForText(t *testing.T, output *subproc.Tail, want string) string {
	t.Helper()
	for range 500 {
		if text := output.String(); strings.Contains(text, want) {
			return text
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("output = %q, want %q in it", output.String(), want)
	return ""
}

func TestProcessStop(t *testing.T) {
	tests := []struct {
		name     string
		steps    []string
		stubborn bool
	}{
		{"program", []string{"serve", "wait"}, false},
		{"child", []string{"child", "serve", "wait"}, false},
		{"grandchild", []string{"child", "child", "serve", "wait"}, false},
		{"program that ignores the request", []string{"deaf", "serve", "wait"}, true},
		{"child that ignores the request", []string{"child", "deaf", "serve", "wait"}, true},
		{"program that writes without end", []string{"serve", "sleep=1s", "flood"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			p, output := start(t, tt.steps...)
			url := strings.Fields(waitForText(t, output, "http://"))[0]
			if p.State() != nil {
				t.Fatal("State() is set before the end")
			}
			if !testutil.Answers(url) {
				t.Fatalf("%s does not answer", url)
			}
			began := time.Now()
			if err := p.Stop(); err != nil {
				t.Fatal(err)
			}
			took := time.Since(began)
			if tt.stubborn && runtime.GOOS != "windows" && took < 2*time.Second {
				t.Errorf("Stop() took %s, want time for the program to end by itself", took)
			}
			if !tt.stubborn && took > 2*time.Second {
				t.Errorf("Stop() took %s for a program that ends when asked", took)
			}
			if testutil.Answers(url) {
				t.Errorf("%s still answers after Stop()", url)
			}
			if p.State() == nil {
				t.Error("State() = nil after Stop()")
			}
			if err := p.Stop(); err != nil {
				t.Errorf("second Stop() = %v", err)
			}
		})
	}
}

func TestProcessEndsByItself(t *testing.T) {
	p, output := start(t, "say=hello", "exit=3")
	select {
	case <-p.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not end")
	}
	if got := p.State().ExitCode(); got != 3 {
		t.Errorf("exit code = %d, want 3", got)
	}
	if got := output.String(); got != "hello\n" {
		t.Errorf("output = %q", got)
	}
}

func TestProcessLeavesNothingBehind(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no list of what an ended program started")
	}
	p, output := start(t, "orphan", "serve", "wait")
	url := strings.Fields(waitForText(t, output, "http://"))[0]
	select {
	case <-p.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the program did not end")
	}
	if testutil.Answers(url) {
		t.Errorf("%s still answers after the program that started it ended", url)
	}
}

func TestProcessInputStaysOpen(t *testing.T) {
	p, output := start(t, "say=reading", "stdin")
	waitForText(t, output, "reading")
	select {
	case <-p.Done():
		t.Fatalf("the program ended: %s", output)
	case <-time.After(300 * time.Millisecond):
	}
}

func TestStartRefuses(t *testing.T) {
	for _, argv := range [][]string{nil, {"bash", "-c", "true"}, {"muxon-no-such-program"}} {
		if p, err := subproc.Start(argv, subproc.Options{}); err == nil {
			t.Errorf("Start(%q) = %v, want an error", argv, p)
		}
	}
}

func TestTailReadsOn(t *testing.T) {
	tail := subproc.NewTail(8)
	_, more := tail.Written()
	if _, err := tail.Write([]byte("abc")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-more:
	case <-time.After(time.Second):
		t.Fatal("no signal for the write")
	}
	steps := []struct {
		write     string
		after     int64
		want      string
		wantStart int64
	}{
		{"", 0, "abc", 0},
		{"", 3, "", 3},
		{"def", 3, "def", 3},
		{"ghijk", 6, "ghijk", 6},
		{"", 0, "defghijk", 3},
		{"lmnopqrstu", 11, "nopqrstu", 13},
		{"", 99, "", 21},
	}
	for _, step := range steps {
		if _, err := tail.Write([]byte(step.write)); err != nil {
			t.Fatal(err)
		}
		got, start := tail.After(step.after)
		if string(got) != step.want || start != step.wantStart {
			t.Errorf("After(%d) = %q from %d, want %q from %d", step.after, got, start, step.want, step.wantStart)
		}
	}
}

func TestRunToStillEndsWithItsContext(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	code, err := subproc.RunTo(ctx, testutil.Program(t, "child", "deaf", "wait"), subproc.Options{Output: subproc.NewTail(100)})
	if code != -1 || err == nil {
		t.Errorf("RunTo() = %d, %v, want -1 and the end of the context", code, err)
	}
}
