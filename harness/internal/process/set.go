package process

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const (
	// maxLive is how many processes can run at the same time.
	maxLive = 4
	// maxEnded is how many are still listed after their end.
	maxEnded = 4
	// outputLimit is how much output of each is kept.
	outputLimit = 256 << 10
)

// ErrClosed is returned by [Set.Start] after [Set.Close].
var ErrClosed = errors.New("the session has ended")

// Set holds the processes of a session. The caller must call [Set.Close]. It is safe for
// concurrent use.
type Set struct {
	mu     sync.Mutex
	closed bool
	// all are the processes from the oldest to the newest.
	all      []*Process
	watchers map[*watcher]struct{}
}

type watcher struct{ changed func() }

// NewSet returns a set without processes.
func NewSet() *Set { return &Set{watchers: map[*watcher]struct{}{}} }

// List returns the processes from the oldest to the newest. Of those that ended, only the
// last few are there.
func (s *Set) List() []*Process {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.all)
}

// Live returns the processes that run, or will again after a pause.
func (s *Set) Live() []*Process {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.liveLocked()
}

func (s *Set) liveLocked() []*Process {
	return slices.DeleteFunc(slices.Clone(s.all), func(p *Process) bool { return !p.infoLocked().Live() })
}

// Watch calls changed after a process started, printed something or ended, until the
// returned function is called. changed must return quickly and may run on any goroutine.
func (s *Set) Watch(changed func()) (stop func()) {
	w := &watcher{changed: changed}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.watchers[w] = struct{}{}
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.watchers, w)
	}
}

func (s *Set) changed() {
	s.mu.Lock()
	watchers := make([]*watcher, 0, len(s.watchers))
	for w := range s.watchers {
		watchers = append(watchers, w)
	}
	s.mu.Unlock()
	for _, w := range watchers {
		w.changed()
	}
}

// Room returns an error when no process with that name can start now.
func (s *Set) Room(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.roomLocked(name)
}

func (s *Set) roomLocked(name string) error {
	if s.closed {
		return ErrClosed
	}
	live := s.liveLocked()
	names := make([]string, len(live))
	for i, p := range live {
		if names[i] = p.info.Name; names[i] == name {
			return fmt.Errorf("%q is already running; stop it first or use another name", name)
		}
	}
	if len(live) >= maxLive {
		return fmt.Errorf("at most %d processes can run; stop one first: %s", maxLive, strings.Join(names, ", "))
	}
	return nil
}

// Start runs argv in the background. opt.Output is not used. An ended process with the
// same name is no longer listed.
func (s *Set) Start(name string, argv []string, opt subproc.Options) (*Process, error) {
	if err := s.Room(name); err != nil {
		return nil, err
	}
	p := &Process{set: s, output: subproc.NewTail(outputLimit), info: Info{Name: name, Argv: slices.Clone(argv), Dir: opt.Dir}}
	opt.Output = p
	p.opt = opt
	run, err := subproc.Start(argv, opt)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	if err := s.roomLocked(name); err != nil {
		s.mu.Unlock()
		p.end(run)
		return nil, err
	}
	s.forgetLocked(name)
	s.all = append(s.all, p)
	p.beginLocked(run)
	s.mu.Unlock()
	s.changed()
	return p, nil
}

// forgetLocked makes room in the list for a process with that name.
func (s *Set) forgetLocked(name string) {
	ended := len(s.all) - len(s.liveLocked())
	s.all = slices.DeleteFunc(s.all, func(p *Process) bool {
		if p.infoLocked().Live() || p.info.Name != name && ended <= maxEnded {
			return false
		}
		ended--
		return true
	})
}

// Pause stops the processes that run, until [Set.Resume]. The harness does this while it
// checks the work, because a server can hold a port or a build folder that the check needs.
func (s *Set) Pause() {
	s.mu.Lock()
	running := slices.DeleteFunc(s.liveLocked(), func(p *Process) bool { return p.info.State != Running })
	for _, p := range running {
		p.info.State = Paused
	}
	s.mu.Unlock()
	stopAll(running)
	for _, p := range running {
		p.note("stopped while muxon checks the work")
	}
}

// Resume starts the processes that [Set.Pause] stopped again, except those that somebody
// stopped since.
func (s *Set) Resume() {
	for _, p := range s.Live() {
		if p.Info().State != Paused {
			continue
		}
		p.note("started again")
		run, err := subproc.Start(p.info.Argv, p.opt)
		if err != nil {
			p.note("could not start: " + err.Error())
		}
		s.mu.Lock()
		again := p.info.State == Paused
		switch {
		case again && err != nil:
			p.info.State, p.info.Code = Exited, -1
		case again:
			p.beginLocked(run)
		}
		s.mu.Unlock()
		if !again && err == nil {
			p.end(run)
		}
		s.changed()
	}
}

// Close stops every process and returns when they are gone. None can start after that.
func (s *Set) Close() {
	s.mu.Lock()
	s.closed = true
	all := slices.Clone(s.all)
	s.mu.Unlock()
	stopAll(all)
}

func stopAll(all []*Process) {
	var stopped sync.WaitGroup
	for _, p := range all {
		stopped.Go(func() {
			p.set.mu.Lock()
			run := p.run
			if p.set.closed && p.infoLocked().Live() {
				p.info.State = Stopped
			}
			p.set.mu.Unlock()
			p.end(run)
		})
	}
	stopped.Wait()
}
