// Package process keeps the commands that a session runs in the background, such as
// servers, watchers and apps.
package process

import (
	"log/slog"
	"slices"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// State says what a process does.
type State int

const (
	// Running is a process that works.
	Running State = iota
	// Paused is one that was stopped for a moment. See [Set.Pause].
	Paused
	// Exited is one that ended by itself.
	Exited
	// Stopped is one that muxon ended, for the model or the user.
	Stopped
)

// Info describes a process at one moment.
type Info struct {
	// Name is what the model calls the process. No other process that a [Set] lists has
	// the same.
	Name string
	Argv []string
	// Dir is the absolute path of the folder it runs in.
	Dir   string
	State State
	// Code is the exit code of a process that [Exited]. It is -1 when a signal ended it,
	// or when it could not start again after a pause.
	Code int
	// ByUser is set when the user stopped it.
	ByUser bool
}

// Live reports whether the process runs, or will again after a pause.
func (i Info) Live() bool { return i.State == Running || i.State == Paused }

// Process is a command in the background. It is safe for concurrent use.
type Process struct {
	set    *Set
	opt    subproc.Options
	output *subproc.Tail

	// The mutex of set guards these.
	info Info
	run  *subproc.Process
}

// Info describes the process as it is now.
func (p *Process) Info() Info {
	p.set.mu.Lock()
	defer p.set.mu.Unlock()
	info := *p.infoLocked()
	info.Argv = slices.Clone(info.Argv)
	return info
}

// infoLocked notes the end of a process that ended by itself and returns its info. Every
// look at the state goes through it, so that whoever [Process.Done] told of the end also
// sees it.
func (p *Process) infoLocked() *Info {
	if p.info.State == Running {
		if code, exited := p.run.Exited(); exited {
			p.info.State, p.info.Code = Exited, code
		}
	}
	return &p.info
}

// Output returns the end of what the process printed.
func (p *Process) Output() string { return p.output.String() }

// OutputFrom returns what the process printed from a position on, and the position after
// it. The first position is 0. Output that is no longer kept is left out.
func (p *Process) OutputFrom(position int64) (output []byte, next int64) {
	return p.output.From(position)
}

// Done is closed when the process ends, and [Process.Info] then says how. After a pause
// it is another channel.
func (p *Process) Done() <-chan struct{} {
	p.set.mu.Lock()
	defer p.set.mu.Unlock()
	return p.run.Done()
}

// Over reports whether the process ended for good and has printed everything.
func (p *Process) Over() bool {
	p.set.mu.Lock()
	defer p.set.mu.Unlock()
	if p.infoLocked().Live() {
		return false
	}
	_, exited := p.run.Exited()
	return exited
}

// Stop ends the process and everything that it started, and returns when they are gone.
// It does nothing when the process has ended.
func (p *Process) Stop() { p.stop(false) }

// StopByUser is [Process.Stop] for an interface, so that the model learns who did it.
func (p *Process) StopByUser() { p.stop(true) }

func (p *Process) stop(byUser bool) {
	p.set.mu.Lock()
	run, live := p.run, p.infoLocked().Live()
	if live {
		p.info.State, p.info.ByUser = Stopped, byUser
	}
	p.set.mu.Unlock()
	if live {
		p.set.changed()
	}
	p.end(run)
}

// end stops a run of the process. One that can't be stopped is only logged.
func (p *Process) end(run *subproc.Process) {
	if err := run.Stop(); err != nil {
		slog.Warn("could not stop a process", "name", p.info.Name, "err", err)
	}
}

// Write takes the output of the command.
func (p *Process) Write(output []byte) (int, error) {
	n, err := p.output.Write(output)
	p.set.changed()
	return n, err
}

// note adds a line of muxon to the output.
func (p *Process) note(text string) {
	_, _ = p.Write([]byte("\n[muxon: " + text + "]\n")) // A Tail takes everything.
}

// beginLocked makes run the command behind the process.
func (p *Process) beginLocked(run *subproc.Process) {
	p.run, p.info.State = run, Running
	go func() {
		<-run.Done()
		p.set.changed()
	}()
}
