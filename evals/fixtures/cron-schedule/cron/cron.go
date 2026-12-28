// Package cron parses schedules and finds when they run next.
package cron

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// field describes one position in a schedule.
type field struct {
	name     string
	min, max int
}

var fields = [5]field{
	{name: "minute", min: 0, max: 59},
	{name: "hour", min: 0, max: 23},
	{name: "day of month", min: 1, max: 31},
	{name: "month", min: 1, max: 12},
	{name: "day of week", min: 0, max: 7},
}

// Schedule is a parsed schedule. The zero value never runs.
type Schedule struct {
	sets [5]uint64
}

// Parse reads a schedule. See docs/cron.md for the format.
func Parse(spec string) (Schedule, error) {
	parts := strings.Fields(spec)
	if len(parts) != len(fields) {
		return Schedule{}, fmt.Errorf("schedule %q has %d fields, want %d", spec, len(parts), len(fields))
	}
	var s Schedule
	for i, part := range parts {
		set, err := parseField(fields[i], part)
		if err != nil {
			return Schedule{}, fmt.Errorf("schedule %q: %w", spec, err)
		}
		s.sets[i] = set
	}
	return s, nil
}

// parseField handles "*" and single numbers.
// TODO: lists, ranges, steps and names.
func parseField(f field, text string) (uint64, error) {
	if text == "*" {
		var set uint64
		for v := f.min; v <= f.max; v++ {
			set |= 1 << v
		}
		return set, nil
	}
	v, err := strconv.Atoi(text)
	if err != nil || v < f.min || v > f.max {
		return 0, fmt.Errorf("%s: bad value %q", f.name, text)
	}
	return 1 << v, nil
}

// Next returns the first run after t, or the zero time when there is none.
// TODO: only handles schedules that run every day.
func (s Schedule) Next(t time.Time) time.Time {
	next := t.Truncate(time.Minute).Add(time.Minute)
	for range 24 * 60 {
		if s.sets[0]&(1<<next.Minute()) != 0 && s.sets[1]&(1<<next.Hour()) != 0 {
			return next
		}
		next = next.Add(time.Minute)
	}
	return time.Time{}
}
