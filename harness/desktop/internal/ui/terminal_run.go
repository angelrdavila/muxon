package ui

import (
	"bytes"
	"errors"
	"log/slog"
	"sync"

	"github.com/angelrdavila/muxon/harness/desktop/internal/platform"
)

// maxWaiting is how much output waits to be drawn before the programs have to. It is
// still drawn after the user stops them, which must not take long.
const maxWaiting = 128 << 10

// terminalRun is what runs in a terminal.
type terminalRun interface {
	// take returns the next output to draw, up to limit bytes. Once there is none left, it
	// returns how the program ended, or nil while it runs.
	take(limit int) ([]byte, *shellEnd)
	// send gives the program text as if it was typed.
	send(text string) error
	resize(columns, rows int) error
	// close ends the program if it belongs to the terminal. It can take a few seconds.
	close() error
}

// shellRun is a shell from its start to its end, with the output that waits to be drawn.
// It is safe for concurrent use.
type shellRun struct {
	// wake says that there is something to draw.
	wake func()
	// started is closed when the shell runs or could not start.
	started chan struct{}

	mu sync.Mutex
	// room tells the reader that output was drawn.
	room  *sync.Cond
	shell *platform.Shell
	// early is what was typed before the shell started.
	early         string
	columns, rows int
	output        []byte
	closed        bool
	// end is how the shell ended, or nil.
	end *shellEnd
}

// shellEnd is how a shell ended.
type shellEnd struct {
	name string
	code int
	// err says why it did not start.
	err error
}

// runShell starts a shell of a size, without waiting for it.
func runShell(start func(platform.ShellOptions) (*platform.Shell, error), opt platform.ShellOptions, wake func()) *shellRun {
	r := &shellRun{wake: wake, started: make(chan struct{}), columns: opt.Columns, rows: opt.Rows}
	r.room = sync.NewCond(&r.mu)
	go r.run(start, opt)
	return r
}

func (r *shellRun) run(start func(platform.ShellOptions) (*platform.Shell, error), opt platform.ShellOptions) {
	shell, err := start(opt)
	if err != nil {
		close(r.started)
		r.finish(shellEnd{err: err})
		return
	}
	if err := r.join(shell, opt); err != nil {
		slog.Error("give the shell what came before it", "err", err)
	}
	close(r.started)
	var plain plainOutput
	p := make([]byte, 32<<10)
	for {
		n, err := shell.Read(p)
		if err != nil {
			break
		}
		r.add(plain.next(p[:n]))
	}
	r.finish(shellEnd{name: shell.Name(), code: shell.Wait()})
}

// join gives the shell what came before it started.
func (r *shellRun) join(shell *platform.Shell, opt platform.ShellOptions) (err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.shell = shell
	if r.columns != opt.Columns || r.rows != opt.Rows {
		err = shell.Resize(r.columns, r.rows)
	}
	return errors.Join(err, shell.Send(r.early))
}

func (r *shellRun) add(output []byte) {
	r.mu.Lock()
	for len(r.output) >= maxWaiting && !r.closed {
		r.room.Wait()
	}
	if !r.closed {
		r.output = append(r.output, output...)
	}
	r.mu.Unlock()
	r.wake()
}

func (r *shellRun) finish(end shellEnd) {
	r.mu.Lock()
	r.end = &end
	r.mu.Unlock()
	r.wake()
}

func (r *shellRun) take(limit int) ([]byte, *shellEnd) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.output) == 0 {
		return nil, r.end
	}
	n := min(limit, len(r.output))
	next := r.output[:n:n]
	r.output = r.output[n:]
	r.room.Signal()
	return next, nil
}

func (r *shellRun) send(text string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.shell == nil {
		r.early += text
		return nil
	}
	return r.shell.Send(text)
}

func (r *shellRun) resize(columns, rows int) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.columns, r.rows = columns, rows
	if r.shell == nil || r.end != nil {
		return nil
	}
	return r.shell.Resize(columns, rows)
}

// close ends the shell and its programs, and drops their output.
func (r *shellRun) close() error {
	r.mu.Lock()
	r.closed = true
	r.output = nil
	r.room.Broadcast()
	r.mu.Unlock()
	<-r.started
	if r.shell == nil {
		return nil
	}
	return r.shell.Close()
}

// plainOutput changes the command "777;fluidui;cat;" for FluidUI. With it any file that is
// printed can make FluidUI hide all later output and keep it in memory. Other terminals use
// this number for notifications, which muxon does not show.
type plainOutput struct {
	// seen is the end of the output so far, without control characters.
	seen []byte
}

var hides = []byte("777;fluidui;cat;")

// next returns output as it can be drawn. FluidUI takes the command with control characters
// in between too, so they do not count here. The DEL that next puts into it breaks the
// command, and does nothing in other text.
func (p *plainOutput) next(output []byte) []byte {
	const del = 0x7f
	plain := make([]byte, 0, len(output)+1)
	for _, b := range output {
		if b >= ' ' {
			if p.seen = append(p.seen, b); bytes.HasSuffix(p.seen, hides) {
				plain = append(plain, del)
			}
		}
		plain = append(plain, b)
	}
	p.seen = bytes.Clone(p.seen[max(0, len(p.seen)-len(hides)):])
	return plain
}
