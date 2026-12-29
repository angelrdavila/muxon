package platform

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
)

const (
	// patience is how long programs have to end by themselves before they are killed,
	// and how long muxon then waits until they are gone.
	patience = time.Second
	// lastWords is how long the output of a shell that ended can still be read.
	lastWords = time.Second
	// maxTyped is how much text may wait for a program that does not read.
	maxTyped = 4 << 20
)

// ErrNotReading is returned when a lot of text already waits for the programs in the
// terminal.
var ErrNotReading = errors.New("the program in the terminal does not read what is typed")

// inherited is the environment that muxon was started with. The shell of the user gets
// this one, because muxon and its libraries add to their own later, such as the keys in
// the .env of a project.
var inherited = os.Environ()

// ShellOptions says how a shell starts.
type ShellOptions struct {
	// Program is the shell. If it is empty, it is the one that the user has set or, if
	// there is none, one that every such system has.
	Program string
	Dir     string
	// Columns and Rows are the size of the terminal.
	Columns, Rows int
	// Env adds KEY=value entries to the environment that muxon was started with.
	Env []string
}

// Shell is a shell of the user in a terminal of its own, with every program that it
// starts. It is safe for concurrent use. The caller must read all output, or the
// programs wait, and must call [Shell.Close].
type Shell struct {
	name string
	term *terminal
	// ended is closed when the shell and its programs have ended, and code is set.
	ended chan struct{}
	code  int
	// ending ends the programs, once, and survived is what came of it.
	ending   sync.Once
	survived error

	mu     sync.Mutex
	typed  []byte
	queued int
	wake   chan struct{}
}

// StartShell starts a shell the way a terminal app of the system does.
func StartShell(opt ShellOptions) (*Shell, error) {
	program := opt.Program
	if program == "" {
		program = userShell(inherited)
	}
	cmd := subproc.Command(context.Background(), program)
	name := strings.TrimSuffix(filepath.Base(cmd.Path), ".exe")
	if cmd.Err != nil {
		return nil, fmt.Errorf("start the shell %s: %w", program, cmd.Err)
	}
	cmd.Dir = opt.Dir
	cmd.Env = environment(inherited, opt)
	term, err := openTerminal(cmd, opt.Columns, opt.Rows)
	if err != nil {
		return nil, fmt.Errorf("start the shell %s in %s: %w", program, opt.Dir, err)
	}
	s := &Shell{name: name, term: term, ended: make(chan struct{}), wake: make(chan struct{}, 1)}
	go s.wait()
	go s.write()
	return s, nil
}

// environment is env without the size of another terminal, and with what opt adds.
func environment(env []string, opt ShellOptions) []string {
	env = slices.DeleteFunc(slices.Clone(env), func(entry string) bool {
		key, _, _ := strings.Cut(entry, "=")
		return strings.EqualFold(key, "COLUMNS") || strings.EqualFold(key, "LINES")
	})
	env = append(env, language(env)...)
	if opt.Dir != "" {
		env = append(env, "PWD="+opt.Dir)
	}
	return append(env, opt.Env...)
}

// value returns what key is set to in env, or "".
func value(env []string, key string) string {
	for _, entry := range slices.Backward(env) {
		if name, set, ok := strings.Cut(entry, "="); ok && name == key {
			return set
		}
	}
	return ""
}

// Name is the name of the shell, such as zsh.
func (s *Shell) Name() string { return s.name }

// Read returns output of the programs. It returns [io.EOF] when all of them ended.
func (s *Shell) Read(p []byte) (int, error) {
	n, err := s.term.Read(p)
	if n <= 0 && err != nil {
		return 0, io.EOF
	}
	return n, nil
}

// Send gives text to the programs as if it was typed. It does not wait until they read
// it.
func (s *Shell) Send(text string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.queued+len(text) > maxTyped {
		return ErrNotReading
	}
	s.typed = append(s.typed, text...)
	s.queued += len(text)
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}

func (s *Shell) write() {
	for {
		select {
		case <-s.ended:
			return
		case <-s.wake:
		}
		s.mu.Lock()
		text := s.typed
		s.typed = nil
		s.mu.Unlock()
		if _, err := s.term.Write(text); err != nil {
			return
		}
		s.mu.Lock()
		s.queued -= len(text)
		s.mu.Unlock()
	}
}

// Resize tells the programs the new size of the terminal.
func (s *Shell) Resize(columns, rows int) error { return s.term.resize(columns, rows) }

// Wait returns the exit code of the shell when it ended, and with it every program that
// it left behind. It is 128 more than the number of the signal that ended the shell.
func (s *Shell) Wait() int {
	<-s.ended
	return s.code
}

func (s *Shell) wait() {
	s.code = s.term.wait()
	s.end()
	s.term.hangUp(lastWords)
	close(s.ended)
}

func (s *Shell) end() { s.ending.Do(func() { s.survived = s.term.end() }) }

// Close ends the shell and every program that it started: first politely, then by force.
// It returns after a few seconds at the latest, with an error when a program is left.
func (s *Shell) Close() error {
	s.term.hangUp(0)
	s.end()
	select {
	case <-s.ended:
	case <-time.After(patience):
	}
	return s.survived
}
