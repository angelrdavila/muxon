package process

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const roleKey = "MUXON_TEST_ROLE"

func TestMain(m *testing.M) {
	switch os.Getenv(roleKey) {
	case "":
		os.Exit(m.Run())
	case "fail":
		fmt.Println("broken")
		os.Exit(3)
	default:
		fmt.Println("ready")
		time.Sleep(time.Minute)
	}
}

// newSet returns a set that is closed before the folders that [begin] makes are removed,
// because Windows does not remove a folder that a program runs in.
func newSet(t *testing.T) *Set {
	t.Helper()
	t.TempDir()
	s := NewSet()
	t.Cleanup(s.Close)
	return s
}

func begin(t *testing.T, s *Set, name, role string) *Process {
	t.Helper()
	p, err := s.Start(name, []string{os.Args[0]}, subproc.Options{Dir: t.TempDir(), Env: []string{roleKey + "=" + role}})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// expect waits until p is in state and has printed text.
func expect(t *testing.T, p *Process, state State, text string) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); p.Info().State != state || !strings.Contains(p.Output(), text); time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("%+v printed %q, want state %d and %q", p.Info(), p.Output(), state, text)
		}
	}
}

func TestExit(t *testing.T) {
	t.Parallel()
	p := begin(t, newSet(t), "web", "fail")
	expect(t, p, Exited, "broken")
	if code := p.Info().Code; code != 3 {
		t.Errorf("Code = %d, want 3", code)
	}
}

func TestStop(t *testing.T) {
	t.Parallel()
	s := newSet(t)
	one, two := begin(t, s, "one", "serve"), begin(t, s, "two", "serve")
	one.Stop()
	two.StopByUser()
	two.Stop()
	for p, byUser := range map[*Process]bool{one: false, two: true} {
		if info := p.Info(); info.State != Stopped || info.ByUser != byUser {
			t.Errorf("Info() = %+v, want stopped, by the user: %t", info, byUser)
		}
		select {
		case <-p.Done():
		default:
			t.Errorf("%s still runs", p.Info().Name)
		}
	}
	if len(s.Live()) != 0 || len(s.List()) != 2 {
		t.Errorf("%d live of %d, want 0 of 2", len(s.Live()), len(s.List()))
	}
}

func TestPauseAndResume(t *testing.T) {
	t.Parallel()
	s := newSet(t)
	web, stopped, ended := begin(t, s, "web", "serve"), begin(t, s, "stopped", "serve"), begin(t, s, "ended", "fail")
	expect(t, web, Running, "ready")
	expect(t, ended, Exited, "broken")
	first := web.Done()
	s.Pause()
	select {
	case <-first:
	default:
		t.Error("a paused process still runs")
	}
	if info := web.Info(); info.State != Paused || !info.Live() {
		t.Errorf("Info() = %+v, want paused", info)
	}
	stopped.StopByUser()
	s.Resume()
	expect(t, web, Running, "started again]\nready")
	if stopped.Info().State != Stopped || ended.Info().State != Exited {
		t.Errorf("after the pause: %+v and %+v, want both as they were", stopped.Info(), ended.Info())
	}
}

func TestResumeOfAProgramThatIsGone(t *testing.T) {
	t.Parallel()
	s := newSet(t)
	p := begin(t, s, "web", "serve")
	s.Pause()
	p.opt.Dir += "/gone"
	s.Resume()
	expect(t, p, Exited, "could not start: ")
	if code := p.Info().Code; code != -1 {
		t.Errorf("Code = %d, want -1", code)
	}
}

func TestRoom(t *testing.T) {
	t.Parallel()
	s := newSet(t)
	for i := range maxLive {
		begin(t, s, fmt.Sprintf("p%d", i), "serve")
	}
	if err := s.Room("p0"); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Errorf("Room(p0) = %v, want that it runs", err)
	}
	if err := s.Room("more"); err == nil || !strings.Contains(err.Error(), "p0, p1") {
		t.Errorf("Room(more) = %v, want what to stop", err)
	}
	for _, p := range s.List() {
		p.Stop()
	}
	if again := begin(t, s, "p0", "fail"); len(s.List()) != maxLive || s.List()[maxLive-1] != again {
		t.Errorf("%d are listed, want %d with the new p0 at the end", len(s.List()), maxLive)
	}
	for i := range 3 * maxEnded {
		expect(t, begin(t, s, fmt.Sprintf("q%d", i), "fail"), Exited, "")
	}
	if n := len(s.List()); n > maxEnded+1 {
		t.Errorf("%d ended processes are listed", n)
	}
}

func TestClose(t *testing.T) {
	t.Parallel()
	s := NewSet()
	p := begin(t, s, "web", "serve")
	s.Close()
	s.Close()
	if info := p.Info(); info.State != Stopped {
		t.Errorf("Info() = %+v, want stopped", info)
	}
	if _, err := s.Start("web", []string{os.Args[0]}, subproc.Options{}); !errors.Is(err, ErrClosed) {
		t.Errorf("Start() error = %v, want ErrClosed", err)
	}
}

func TestWatch(t *testing.T) {
	t.Parallel()
	s := newSet(t)
	changes := make(chan struct{}, 1000)
	stop := s.Watch(func() { changes <- struct{}{} })
	next := func(what string) {
		t.Helper()
		select {
		case <-changes:
		case <-time.After(20 * time.Second):
			t.Fatalf("no call after %s", what)
		}
	}
	p := begin(t, s, "web", "serve")
	next("the start")
	expect(t, p, Running, "ready")
	next("the output")
	if p.Over() {
		t.Error("Over() while it runs")
	}
	p.Stop()
	if !p.Over() {
		t.Error("not over after Stop")
	}
	next("the end")
	stop()
	time.Sleep(50 * time.Millisecond)
	for len(changes) > 0 {
		<-changes
	}
	begin(t, s, "web", "serve")
	if len(changes) > 0 {
		t.Error("called after the end")
	}
}
