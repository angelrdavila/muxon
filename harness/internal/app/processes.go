package app

import (
	"fmt"
	"log/slog"

	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

// Process is a program that the model keeps running, in plain words.
type Process struct {
	Name string
	// Command is what runs, and Place says where.
	Command, Place string
	// Stopping is set once the process was told to end.
	Stopping bool
}

// Processes returns what runs now, in the order it was started. [ProcessesChanged] says
// when to ask again.
func (s *Session) Processes() []Process {
	s.mu.Lock()
	manager := s.processes
	s.mu.Unlock()
	var list []Process
	for _, p := range manager.Running() {
		list = append(list, Process{
			Name: p.Name(), Command: tools.FormatCommand(p.Argv()), Place: commandPlace(p.Place()), Stopping: p.Stopping(),
		})
	}
	return list
}

// StopProcess stops a process and returns at once. It is gone from [Session.Processes]
// when it has ended, with everything it started.
func (s *Session) StopProcess(name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	p := s.processes.Find(name)
	if p == nil || !p.Running() {
		return fmt.Errorf("no process named %q is running", name)
	}
	s.stops.Go(func() {
		if err := p.Stop(process.ByUser); err != nil {
			slog.Warn("could not stop a process", "err", err)
		}
	})
	return nil
}

// DescribeProcesses says how many processes run. It is empty when none do.
func DescribeProcesses(list []Process) string {
	if len(list) == 0 {
		return ""
	}
	return plural(len(list), "process", "processes") + " running"
}

func (s *Session) processesChanged() { s.emit(ProcessesChanged{}) }

// replaceProcessesLocked forgets the processes and stops them in the background.
func (s *Session) replaceProcessesLocked() {
	if s.closed {
		return
	}
	old := s.processes
	s.processes = process.NewManager(s.processesChanged)
	s.stops.Go(func() { closeProcesses(old) })
	s.emitLocked(ProcessesChanged{})
}

func closeProcesses(manager *process.Manager) {
	if err := manager.Close(); err != nil {
		slog.Warn("could not stop all processes", "err", err)
	}
}
