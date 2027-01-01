package app

import (
	"context"
	"fmt"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/turns"
)

// CommandWaits is sent when a command has to wait for the long commands of other sessions,
// and again, with Started set, when it no longer does. Nothing follows if the goal is stopped
// first. The waiting does not count toward the time limit of the command.
type CommandWaits struct {
	Command []string
	Started bool
	// Waited is how long it waited, once it has started.
	Waited time.Duration
}

func (CommandWaits) sessionEvent() {}

// Describe says it in words for the user.
func (e CommandWaits) Describe() string {
	command := tools.FormatCommand(e.Command)
	if e.Started {
		return fmt.Sprintf("Started after waiting %s: %s", e.Waited.Round(time.Second), command)
	}
	return fmt.Sprintf("Waiting to run %s. Other sessions are running %d long commands, and muxon runs no more at once so that your computer stays usable", command, turns.Most)
}

// TakeTurn lets long commands wait for those of other sessions, in this program and in
// others, and tells show about it.
func TakeTurn(show func(CommandWaits)) tools.TakeTurn {
	return func(ctx context.Context, argv []string, limit time.Duration) (func(), error) {
		var since time.Time
		release, err := turns.Take(ctx, limit, func() {
			since = time.Now()
			show(CommandWaits{Command: argv})
		})
		if err == nil && !since.IsZero() {
			show(CommandWaits{Command: argv, Started: true, Waited: time.Since(since)})
		}
		return release, err
	}
}

func (s *Session) takeTurn(ctx context.Context, argv []string, limit time.Duration) (release func(), err error) {
	return TakeTurn(func(ev CommandWaits) { s.emit(ev) })(ctx, argv, limit)
}
