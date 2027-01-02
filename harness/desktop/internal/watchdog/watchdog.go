// Package watchdog notices when the thread that draws the window stops responding, and writes
// what every goroutine is doing to a file while it is still stuck.
package watchdog

import (
	"context"
	"log/slog"
	"time"
)

const (
	pingEvery  = time.Second
	checkEvery = 250 * time.Millisecond
	// lateCheck is how long after the last check another one tells nothing about the window,
	// because the watchdog did not run either: the computer slept, or was too busy for both.
	lateCheck = time.Second
	// firstDump and secondDump are how long the window is stuck before each file. Two with the
	// same stack are a deadlock, and two that differ are slow work.
	firstDump  = 2 * time.Second
	secondDump = 10 * time.Second
	// dumpPause is how long after a file a short freeze gets none. A long one always does.
	dumpPause = time.Minute
)

// Options configures a watchdog.
type Options struct {
	// Post runs a function on the thread to watch. It may block, and need not run the function
	// while the app starts or ends.
	Post func(func())
	// Dir is the folder for the files.
	Dir string
	// Version is the version of the app.
	Version string
	Log     *slog.Logger
}

// Run watches the thread until ctx ends. Nothing counts as a freeze before the thread answers for
// the first time.
func Run(ctx context.Context, opt Options) {
	d := &watchdog{Options: opt, now: time.Now}
	d.run(ctx)
}

type watchdog struct {
	Options
	now      func() time.Time
	lastDump time.Time
}

func (d *watchdog) run(ctx context.Context) {
	select {
	case <-ctx.Done():
		return
	case <-d.ping():
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(pingEvery):
		}
		if !d.await(ctx, d.ping()) {
			return
		}
	}
}

// ping asks the thread for an answer. It posts from a goroutine of its own, which outlives the
// watchdog only if Post never returns.
func (d *watchdog) ping() <-chan struct{} {
	answer := make(chan struct{}, 1)
	go d.Post(func() { answer <- struct{}{} })
	return answer
}

// await waits for the answer and reports a freeze. It returns false when ctx ends first.
func (d *watchdog) await(ctx context.Context, answer <-chan struct{}) bool {
	check := time.NewTicker(checkEvery)
	defer check.Stop()
	var stuck time.Duration
	last := d.now()
	count := func() {
		now := d.now()
		if passed := now.Sub(last); passed < lateCheck {
			stuck += passed
		}
		last = now
	}
	pending := []time.Duration{firstDump, secondDump}
	for {
		select {
		case <-ctx.Done():
			return false
		case <-answer:
			count()
			if stuck >= firstDump {
				d.Log.Warn("the window responds again", "stuck", stuck.Round(time.Millisecond))
			}
			return true
		case <-check.C:
		}
		if ctx.Err() != nil {
			return false
		}
		count()
		if len(pending) > 0 && stuck >= pending[0] {
			d.report(stuck, pending[0] == firstDump)
			pending = pending[1:]
		}
	}
}

// report writes a file about a freeze, unless it is short and the last file is recent.
func (d *watchdog) report(stuck time.Duration, short bool) {
	now := d.now()
	if short && !d.lastDump.IsZero() && now.Sub(d.lastDump) < dumpPause {
		return
	}
	d.lastDump = now
	path, err := writeDump(d.Dir, d.Version, now, stuck)
	if err != nil {
		d.Log.Error("the window does not respond, and the stacks could not be written", "stuck", stuck.Round(time.Millisecond), "err", err)
		return
	}
	d.Log.Warn("the window does not respond", "stuck", stuck.Round(time.Millisecond), "stacks", path)
	if err := prune(d.Dir); err != nil {
		d.Log.Warn("remove old stacks of a window that did not respond", "err", err)
	}
}
