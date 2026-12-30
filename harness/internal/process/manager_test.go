package process_test

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

const patience = 10 * time.Second

func newManager(t *testing.T, onChange func()) *process.Manager {
	t.Helper()
	m := process.NewManager(onChange)
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Error(err)
		}
	})
	return m
}

func start(t *testing.T, m *process.Manager, name string, steps ...string) *process.Process {
	t.Helper()
	p, err := m.Start(t.Context(), process.Spec{Name: name, Argv: testutil.Program(t, steps...)})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// readUntil reads until want is in what was read, and returns that.
func readUntil(t *testing.T, p *process.Process, want string) string {
	t.Helper()
	var all strings.Builder
	for deadline := time.Now().Add(patience); time.Now().Before(deadline); {
		p.WaitForOutput(t.Context(), time.Second)
		if out := p.Read(); out.New {
			all.Write(out.Text)
		}
		if strings.Contains(all.String(), want) {
			return all.String()
		}
	}
	t.Fatalf("read %.500q, want %q in it", all.String(), want)
	return ""
}

func startServer(t *testing.T, m *process.Manager, name string, before ...string) (*process.Process, string) {
	t.Helper()
	p := start(t, m, name, append(before, "serve", "wait")...)
	url := strings.TrimSpace(readUntil(t, p, "http://"))
	if !testutil.Answers(url) {
		t.Fatalf("%s does not answer", url)
	}
	return p, url
}

func waitForEnd(t *testing.T, p *process.Process) {
	t.Helper()
	p.WaitForEnd(t.Context(), patience)
	if p.Running() {
		t.Fatalf("%q still runs", p.Name())
	}
}

func TestStatus(t *testing.T) {
	t.Parallel()
	m := newManager(t, nil)
	fine, broken := start(t, m, "fine", "exit=0"), start(t, m, "broken", "exit=4")
	waitForEnd(t, fine)
	waitForEnd(t, broken)
	byUser, byModel := start(t, m, "by user", "wait"), start(t, m, "by model", "wait")
	runs := start(t, m, "runs", "wait")
	if err := byUser.Stop(process.ByUser); err != nil {
		t.Fatal(err)
	}
	if err := byModel.Stop(process.ByModel); err != nil {
		t.Fatal(err)
	}
	if err := byModel.Stop(process.ByUser); err != nil {
		t.Fatal(err)
	}
	for p, want := range map[*process.Process]string{
		fine: "ended with exit code 0", broken: "ended with exit code 4",
		byUser: "was stopped by the user", byModel: "was stopped by you", runs: "is running",
	} {
		if got := p.Status(); got != want {
			t.Errorf("%q: Status() = %q, want %q", p.Name(), got, want)
		}
		if p.Failed() != (p == broken) {
			t.Errorf("%q: Failed() = %t", p.Name(), p.Failed())
		}
	}
	if got := process.Names(m.Running()); got != "runs" {
		t.Errorf("Running() = %s, want runs", got)
	}
}

func TestNames(t *testing.T) {
	t.Parallel()
	m := newManager(t, nil)
	for _, name := range []string{"", "  ", " web", "web\n", "a\x1b[31mb", "a\u202eb", "\xff", strings.Repeat("ä", 41)} {
		if _, err := m.Start(t.Context(), process.Spec{Name: name, Argv: testutil.Program(t, "wait")}); err == nil {
			t.Errorf("Start() took the name %q", name)
		}
	}
	for _, name := range []string{"web", "my server", "сервер", strings.Repeat("ä", 40)} {
		start(t, m, name, "wait")
	}

	first := m.Find("web")
	if _, err := m.Start(t.Context(), process.Spec{Name: "web", Argv: testutil.Program(t, "wait")}); err == nil || !strings.Contains(err.Error(), "already runs") {
		t.Errorf("Start() with the name of a running process: error = %v", err)
	}
	if err := first.Stop(process.ByUser); err != nil {
		t.Fatal(err)
	}
	second := start(t, m, "web", "wait")
	if m.Find("web") != second || slices.Contains(m.List(), first) {
		t.Error("the ended process is still listed under a name that was used again")
	}
	if m.Find("nothing") != nil {
		t.Error("Find() found a process that was never started")
	}
}

func TestNameOfAProcessThatIsBeingStopped(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("Windows ends programs at once")
	}
	m := newManager(t, nil)
	old, url := startServer(t, m, "web", "deaf")
	stopped := make(chan error, 1)
	go func() { stopped <- old.Stop(process.ByUser) }()
	for !old.Stopping() {
		time.Sleep(time.Millisecond)
	}
	if got := old.Status(); got != "is being stopped by the user" {
		t.Errorf("Status() = %q", got)
	}

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if _, err := m.Start(ctx, process.Spec{Name: "web", Argv: testutil.Program(t, "wait")}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Start() with a context that ends: error = %v", err)
	}
	start(t, m, "web", "wait")
	if testutil.Answers(url) {
		t.Error("the old process still answers although the new one was started")
	}
	if err := <-stopped; err != nil {
		t.Error(err)
	}
}

func TestLimits(t *testing.T) {
	t.Parallel()
	m := newManager(t, nil)
	for i := range 8 {
		start(t, m, fmt.Sprint("p", i), "wait")
	}
	if _, err := m.Start(t.Context(), process.Spec{Name: "one more", Argv: testutil.Program(t, "wait")}); err == nil || !strings.Contains(err.Error(), "p0, p1, p2") {
		t.Errorf("Start() of a ninth process: error = %v", err)
	}
	if err := m.Find("p0").Stop(process.ByModel); err != nil {
		t.Fatal(err)
	}
	for i := range 10 {
		waitForEnd(t, start(t, m, fmt.Sprint("ended", i), "exit=0"))
	}
	if got, want := process.Names(m.Running()), "p1, p2, p3, p4, p5, p6, p7"; got != want {
		t.Errorf("running: %s, want %s", got, want)
	}
	start(t, m, "last", "wait")
	if got, want := process.Names(m.List()[7:]), "ended2, ended3, ended4, ended5, ended6, ended7, ended8, ended9, last"; got != want {
		t.Errorf("listed after the running ones: %s, want %s", got, want)
	}
}

func TestStartRefuses(t *testing.T) {
	t.Parallel()
	m := newManager(t, nil)
	if _, err := m.Start(t.Context(), process.Spec{Name: "x", Argv: []string{"muxon-no-such-program"}}); err == nil {
		t.Error("Start() of a program that is missing: no error")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.Start(ctx, process.Spec{Name: "x", Argv: testutil.Program(t, "wait")}); !errors.Is(err, context.Canceled) {
		t.Errorf("Start() after a cancel: error = %v", err)
	}
	if len(m.List()) != 0 {
		t.Errorf("listed: %s", process.Names(m.List()))
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Start(t.Context(), process.Spec{Name: "x", Argv: testutil.Program(t, "wait")}); !errors.Is(err, process.ErrClosed) {
		t.Errorf("Start() after Close(): error = %v", err)
	}
}

func TestCloseStopsEverything(t *testing.T) {
	before := runtime.NumGoroutine()
	var changes atomic.Int32
	m := newManager(t, func() { changes.Add(1) })
	var urls []string
	for name, steps := range map[string][]string{
		"program": nil, "child": {"child"}, "deaf": {"deaf"}, "deaf child": {"child", "deaf"},
	} {
		_, url := startServer(t, m, name, steps...)
		urls = append(urls, url)
	}
	start(t, m, "flood", "flood")
	waitForEnd(t, start(t, m, "ended", "exit=0"))

	began := time.Now()
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("Close() took %s", took)
	}
	for _, url := range urls {
		if testutil.Answers(url) {
			t.Errorf("%s still answers after Close()", url)
		}
	}
	if running := m.Running(); len(running) != 0 {
		t.Errorf("still running: %s", process.Names(running))
	}
	if got := changes.Load(); got != 12 {
		t.Errorf("onChange was called %d times for the start and end of 6 processes", got)
	}
	if err := m.Close(); err != nil {
		t.Errorf("second Close() = %v", err)
	}
	for deadline := time.Now().Add(patience); runtime.NumGoroutine() > before; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("%d goroutines, %d before the test", runtime.NumGoroutine(), before)
		}
	}
}

func TestCloseWhileStarting(t *testing.T) {
	t.Parallel()
	m := newManager(t, nil)
	var starts sync.WaitGroup
	started := make(chan *process.Process, 8)
	for i := range cap(started) {
		starts.Go(func() {
			p, err := m.Start(t.Context(), process.Spec{Name: fmt.Sprint(i), Argv: testutil.Program(t, "wait")})
			switch {
			case err == nil:
				started <- p
			case !errors.Is(err, process.ErrClosed):
				t.Error(err)
			}
		})
	}
	time.Sleep(5 * time.Millisecond)
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	starts.Wait()
	close(started)
	for p := range started {
		if p.Running() {
			t.Errorf("%q still runs after Close()", p.Name())
		}
	}
}

func TestRead(t *testing.T) {
	t.Parallel()
	m := newManager(t, nil)
	p := start(t, m, "p", "say=one", "sleep=1s", "raw=two, first half", "sleep=1s", `raw= and second\n`, "sleep=1s", `raw=50%\r100%`, "wait")
	next := func() string {
		t.Helper()
		p.WaitForOutput(t.Context(), patience)
		out := p.Read()
		if !out.New || out.Cut {
			t.Fatalf("Read() = %+v, want new output", out)
		}
		return string(out.Text)
	}
	for _, want := range []string{"one\n", "two, first half", "two, first half and second\n", "50%\r100%"} {
		if got := next(); got != want {
			t.Fatalf("Read() = %q, want %q", got, want)
		}
	}
	again := p.Read()
	if want := "one\ntwo, first half and second\n50%\r100%"; again.New || string(again.Text) != want {
		t.Errorf("Read() without new output = %+v, want everything again", again)
	}
}

func TestReadAfterMuchOutput(t *testing.T) {
	t.Parallel()
	m := newManager(t, nil)
	p := start(t, m, "p", "say=first", "sleep=500ms", "flood")
	readUntil(t, p, "first")
	p.WaitForEnd(t.Context(), 2*time.Second)
	out := p.Read()
	if !out.New || !out.Cut || len(out.Text) > 64<<10 {
		t.Fatalf("Read() returned %d bytes, new %t, cut %t", len(out.Text), out.New, out.Cut)
	}
	if first := out.Text[0]; first != ' ' && first != '\n' {
		t.Errorf("the output starts within a word: %.20q", out.Text)
	}
}

func TestWaitForOutput(t *testing.T) {
	t.Parallel()
	m := newManager(t, nil)
	quiet := start(t, m, "quiet", "wait")
	timed := func(wait func()) time.Duration {
		began := time.Now()
		wait()
		return time.Since(began)
	}
	if took := timed(func() { quiet.WaitForOutput(t.Context(), 300*time.Millisecond) }); took < 300*time.Millisecond || took > patience/2 {
		t.Errorf("waited %s for a quiet process, want 300ms", took)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if took := timed(func() { quiet.WaitForOutput(ctx, patience) }); took > patience/2 {
		t.Errorf("waited %s although the context ended", took)
	}
	ends := start(t, m, "ends", "sleep=200ms", "exit=1")
	if took := timed(func() { ends.WaitForOutput(t.Context(), patience) }); took > patience/2 || ends.Running() {
		t.Errorf("waited %s for a process that ended (runs: %t)", took, ends.Running())
	}
}
