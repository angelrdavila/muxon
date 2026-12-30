package process

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
)

const (
	// keptOutput is how much of the output of a process is kept in memory.
	keptOutput = 64 << 10
	// settle is how long a program may go on after its first new output, because output
	// seldom comes in one piece.
	settle = 200 * time.Millisecond
)

// Who stopped a process, for [Process.Stop].
const (
	ByUser  = "the user"
	ByModel = "you"
)

// Process is a program that a [Manager] started. It may have ended. It is safe for
// concurrent use.
type Process struct {
	spec     Spec
	run      *subproc.Process
	output   *subproc.Tail
	onChange func()

	mu sync.Mutex
	// seen is the end of the output that was read, and next is where the next read starts.
	seen, next int64
	stoppedBy  string
}

// Name returns the name that the process was started with.
func (p *Process) Name() string { return p.spec.Name }

// Argv returns the program and its arguments.
func (p *Process) Argv() []string { return slices.Clone(p.spec.Argv) }

// Place returns where the process runs. See [Spec].
func (p *Process) Place() string { return p.spec.Place }

// FromWeb reports whether the output may hold content from the web.
func (p *Process) FromWeb() bool { return p.spec.FromWeb }

// Running reports whether the process, or something it started, has not ended.
func (p *Process) Running() bool { return p.run.State() == nil }

// Stopping reports whether the process was told to end and has not ended yet.
func (p *Process) Stopping() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.stoppedBy != "" && p.Running()
}

// Failed reports whether the process ended by itself with an error.
func (p *Process) Failed() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.run.State()
	return state != nil && !state.Success() && p.stoppedBy == ""
}

// Status tells the model what the process does, as the rest of a sentence that starts
// with its name.
func (p *Process) Status() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	state := p.run.State()
	switch {
	case state == nil && p.stoppedBy != "":
		return "is being stopped by " + p.stoppedBy
	case state == nil:
		return "is running"
	case p.stoppedBy != "":
		return "was stopped by " + p.stoppedBy
	case state.ExitCode() < 0:
		return "ended: " + state.String()
	}
	return fmt.Sprintf("ended with exit code %d", state.ExitCode())
}

// Stop ends the process with everything it started, and returns when it has ended. See
// [subproc.Process.Stop]. The first by is remembered.
func (p *Process) Stop(by string) error {
	p.mu.Lock()
	first := p.stoppedBy == "" && p.Running()
	if first {
		p.stoppedBy = by
	}
	p.mu.Unlock()
	if first {
		p.onChange()
	}
	return p.run.Stop()
}

// Output is what a read returns.
type Output struct {
	// Text is as the program wrote it. It may hold control characters and secrets.
	Text []byte
	// New is unset when nothing was written since the last read. Text then repeats what
	// is kept.
	New bool
	// Cut is set when output before Text is missing that was not read.
	Cut bool
}

// Read returns the output since the last read. A last line without an end is returned
// again when it goes on, so that nothing is ever split within a line.
func (p *Process) Read() Output {
	p.mu.Lock()
	defer p.mu.Unlock()
	text, start := p.output.After(p.next)
	end := start + int64(len(text))
	if end <= p.seen {
		text, start = p.output.After(0)
		return Output{Text: wholeWords(text, start > 0), Cut: start > 0}
	}
	cut := start > p.next
	p.seen = end
	p.next = start + int64(bytes.LastIndexAny(text, "\r\n")+1)
	return Output{Text: wholeWords(text, cut), New: true, Cut: cut}
}

// wholeWords drops the first word of text if its start is missing. Half a character or
// half a secret could not be recognized later.
func wholeWords(text []byte, cut bool) []byte {
	if !cut {
		return text
	}
	if i := bytes.IndexAny(text, " \t\r\n"); i >= 0 {
		return text[i:]
	}
	return text
}

// WaitForEnd waits until the process ended, d is over or ctx is done.
func (p *Process) WaitForEnd(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-p.run.Done():
	case <-timer.C:
	case <-ctx.Done():
	}
}

// WaitForOutput waits until there is output that was not read, the process ended, d is
// over or ctx is done.
func (p *Process) WaitForOutput(ctx context.Context, d time.Duration) {
	written, more := p.output.Written()
	p.mu.Lock()
	seen := p.seen
	p.mu.Unlock()
	if written > seen {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-more:
		p.WaitForEnd(ctx, settle)
	case <-p.run.Done():
	case <-timer.C:
	case <-ctx.Done():
	}
}
