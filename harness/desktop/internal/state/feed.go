package state

import (
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// drawEvery limits how often new events are drawn.
const drawEvery = 50 * time.Millisecond

// Feed carries events from a session to the screen, in batches. It is safe for
// concurrent use.
type Feed struct {
	wake func()

	mu      sync.Mutex
	events  []app.Event
	waiting bool
	last    time.Time
}

// NewFeed calls wake when there are events to [Feed.Take], at most 20 times a second.
func NewFeed(wake func()) *Feed { return &Feed{wake: wake} }

// Add queues an event.
func (f *Feed) Add(ev app.Event) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.events = append(f.events, ev)
	if !f.waiting {
		f.waiting = true
		time.AfterFunc(time.Until(f.last.Add(drawEvery)), f.wake)
	}
}

// Take returns the queued events and empties the queue.
func (f *Feed) Take() []app.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	events := f.events
	f.events, f.waiting, f.last = nil, false, time.Now()
	return events
}
