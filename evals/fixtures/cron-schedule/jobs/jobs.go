// Package jobs keeps a set of scheduled jobs and says which are due.
package jobs

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"example.com/scheduler/cron"
)

// Job is a named schedule and the last time that it ran.
type Job struct {
	Name     string
	Schedule cron.Schedule
	LastRun  time.Time
}

// Table holds jobs by name.
type Table struct {
	jobs map[string]*Job
}

// NewTable parses lines of the form "name: schedule". Blank lines and lines
// that start with # are skipped. Every job counts as last run at start.
func NewTable(config string, start time.Time) (*Table, error) {
	t := &Table{jobs: map[string]*Job{}}
	for i, line := range strings.Split(config, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, spec, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("line %d: want name: schedule", i+1)
		}
		name = strings.TrimSpace(name)
		if _, exists := t.jobs[name]; exists {
			return nil, fmt.Errorf("line %d: job %q is defined twice", i+1, name)
		}
		schedule, err := cron.Parse(spec)
		if err != nil {
			return nil, fmt.Errorf("line %d: job %q: %w", i+1, name, err)
		}
		t.jobs[name] = &Job{Name: name, Schedule: schedule, LastRun: start}
	}
	return t, nil
}

// Due returns the names of the jobs that should have run by now, sorted, and
// marks them as run. A job that missed several runs is returned once.
func (t *Table) Due(now time.Time) []string {
	var due []string
	for name, job := range t.jobs {
		next := job.Schedule.Next(job.LastRun)
		if next.IsZero() || next.After(now) {
			continue
		}
		job.LastRun = now
		due = append(due, name)
	}
	slices.Sort(due)
	return due
}
