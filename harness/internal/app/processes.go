package app

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/process"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// Processes returns the commands that the model started in the background, from the oldest
// to the newest. They go on after the goal, until the model or the user stops them or
// [Session.Close]. Of those that ended, only the last few are there.
func (s *Session) Processes() []*process.Process { return s.processes.List() }

// LiveProcesses are those of [Session.Processes] that have not ended.
func (s *Session) LiveProcesses() []*process.Process { return s.processes.Live() }

// WatchProcesses calls changed after a process started, printed something or ended, until
// the returned function is called. changed must return quickly and may run on any
// goroutine.
func (s *Session) WatchProcesses(changed func()) (stop func()) { return s.processes.Watch(changed) }

// DescribeProcess says in a few words what a process does, such as "running".
func DescribeProcess(info process.Info) string {
	switch {
	case info.State == process.Running:
		return "running"
	case info.State == process.Paused:
		return "paused while muxon checks the work"
	case info.State == process.Exited:
		return fmt.Sprintf("ended with exit code %d", info.Code)
	case info.ByUser:
		return "stopped by you"
	default:
		return "stopped"
	}
}

// ProcessOutput returns the last lines that a process printed, as plain text without the values
// of the user's secrets.
func ProcessOutput(p *process.Process, lines int) string {
	text := strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, subproc.PlainText(p.Output()))
	all := strings.Split(mask.Text(strings.TrimSpace(text)), "\n")
	return strings.Join(all[max(0, len(all)-lines):], "\n")
}

// ProcessCommand is the command of a process on one line.
func ProcessCommand(info process.Info) string { return tools.FormatCommand(info.Argv) }
