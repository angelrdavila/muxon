// Package process keeps programs running between tool calls and goals, such as
// development servers and programs that watch files.
package process

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
)

const (
	maxRunning = 8
	// maxEnded is how many ended processes stay listed when another one starts.
	maxEnded      = 8
	maxNameLength = 40
)

// ErrClosed is returned by [Manager.Start] after [Manager.Close].
var ErrClosed = errors.New("no process can be started any more")

// Manager owns named processes and stops them when it is closed. Whatever owns the
// manager decides how long they live. It is safe for concurrent use.
type Manager struct {
	onChange func()
	// starting is held while a process starts, so that mu, which readers need, is not.
	starting sync.Mutex
	watchers sync.WaitGroup

	mu     sync.Mutex
	list   []*Process
	closed bool
}

// NewManager returns a manager without processes. It calls onChange, which may be nil,
// after a process started, was told to stop or ended.
func NewManager(onChange func()) *Manager {
	if onChange == nil {
		onChange = func() {}
	}
	return &Manager{onChange: onChange}
}

// Spec says what to start.
type Spec struct {
	Name string
	Argv []string
	// Place is where the process runs, for people and the model: a slash-separated path
	// from the workspace root.
	Place string
	// FromWeb is set when the output may hold content from the web.
	FromWeb bool
	// Options is passed on to [subproc.Start], except for Output.
	Options subproc.Options
}

// Start starts a process. The name of a process that ended is free again. While one with
// that name is still being stopped, Start waits for its end or for ctx.
func (m *Manager) Start(ctx context.Context, spec Spec) (*Process, error) {
	p, err := m.start(ctx, spec)
	if err != nil {
		return nil, err
	}
	m.onChange()
	return p, nil
}

func (m *Manager) start(ctx context.Context, spec Spec) (*Process, error) {
	m.starting.Lock()
	defer m.starting.Unlock()
	if err := m.Check(spec.Name); err != nil {
		return nil, err
	}
	if old := m.Find(spec.Name); old != nil {
		select {
		case <-old.run.Done():
		case <-ctx.Done():
		}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	output := subproc.NewTail(keptOutput)
	spec.Options.Output = output
	run, err := subproc.Start(spec.Argv, spec.Options)
	if err != nil {
		return nil, err
	}
	p := &Process{spec: spec, run: run, output: output, onChange: m.onChange}
	if !m.add(p) {
		return nil, errors.Join(ErrClosed, run.Stop())
	}
	m.watchers.Go(func() {
		<-run.Done()
		m.onChange()
	})
	return p, nil
}

// Check returns an error that says why no process called name can start now, or nil.
func (m *Manager) Check(name string) error {
	if err := checkName(name); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return ErrClosed
	}
	others := runningOf(m.list)
	for i, p := range others {
		if p.Name() != name {
			continue
		}
		if !p.Stopping() {
			return fmt.Errorf("a process named %q already runs; stop it first or use another name", name)
		}
		others = slices.Delete(others, i, i+1)
		break
	}
	if len(others) >= maxRunning {
		return fmt.Errorf("%d processes already run, which is the limit; stop one first: %s", len(others), Names(others))
	}
	return nil
}

// add lists p in place of an ended process with its name, and reports whether the manager
// still takes processes.
func (m *Manager) add(p *Process) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return false
	}
	m.list = append(slices.DeleteFunc(m.list, func(old *Process) bool { return old.Name() == p.Name() }), p)
	ended := len(m.list) - len(runningOf(m.list))
	m.list = slices.DeleteFunc(m.list, func(old *Process) bool {
		if ended <= maxEnded || old.Running() {
			return false
		}
		ended--
		return true
	})
	return true
}

// Find returns the process called name, or nil. It may have ended.
func (m *Manager) Find(name string) *Process {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.list, func(p *Process) bool { return p.Name() == name })
	if i < 0 {
		return nil
	}
	return m.list[i]
}

// List returns the processes in the order they were started, also some that ended.
func (m *Manager) List() []*Process {
	m.mu.Lock()
	defer m.mu.Unlock()
	return slices.Clone(m.list)
}

// Running returns the processes that have not ended, in the order they were started.
func (m *Manager) Running() []*Process {
	return runningOf(m.List())
}

func runningOf(list []*Process) []*Process {
	return slices.DeleteFunc(slices.Clone(list), func(p *Process) bool { return !p.Running() })
}

// Close stops all processes at the same time and waits for their end, which takes a few
// seconds at most. Nothing can be started afterwards.
func (m *Manager) Close() error {
	m.mu.Lock()
	m.closed = true
	list := slices.Clone(m.list)
	m.mu.Unlock()

	errs := make([]error, len(list))
	var stops sync.WaitGroup
	for i, p := range list {
		stops.Go(func() {
			if err := p.run.Stop(); err != nil {
				errs[i] = fmt.Errorf("stop %q: %w", p.Name(), err)
			}
		})
	}
	stops.Wait()
	// A process that was just starting stops itself, because the manager is closed.
	m.starting.Lock()
	defer m.starting.Unlock()
	err := errors.Join(errs...)
	if err == nil {
		m.watchers.Wait()
	}
	return err
}

// Names lists the names of processes for a message.
func Names(list []*Process) string {
	names := make([]string, len(list))
	for i, p := range list {
		names[i] = p.Name()
	}
	return strings.Join(names, ", ")
}

func checkName(name string) error {
	switch {
	case strings.TrimSpace(name) == "":
		return errors.New("a process needs a name")
	case strings.TrimSpace(name) != name:
		return errors.New("the name of a process can't start or end with a space")
	case utf8.RuneCountInString(name) > maxNameLength:
		return fmt.Errorf("the name of a process can have at most %d characters", maxNameLength)
	case strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) || !utf8.ValidString(name):
		return errors.New("the name of a process can only have characters that can be printed")
	}
	return nil
}
