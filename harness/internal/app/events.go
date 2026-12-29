package app

import (
	"sync"

	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
)

// Event is one change in a session: a [GoalStarted], [AssistantText],
// [ToolActivity], [EngineEvent], [QuestionAsked], [QuestionClosed] or
// [GoalFinished]. Events are plain data and are not changed after they are sent.
type Event interface{ sessionEvent() }

// GoalStarted is sent when a goal begins to run.
type GoalStarted struct{ Text string }

// AssistantText is one complete text from the model.
type AssistantText struct{ Text string }

// ToolActivity is sent before a tool runs and again, with Done set, after it.
type ToolActivity struct{ director.ToolActivity }

// EngineEvent is a step of the engine, such as a check or a model call.
type EngineEvent struct{ observability.Event }

// QuestionAsked is sent when the goal waits for the user. [Session.Answer] with
// the same ID continues it.
type QuestionAsked struct {
	ID      string
	Text    string
	Choices []string
}

// QuestionClosed is sent when a question was answered or its goal was cancelled.
type QuestionClosed struct{ ID string }

// GoalFinished is the last event of a goal.
type GoalFinished struct {
	Outcome director.Outcome
	// Error is set when the goal ended because something went wrong.
	Error string
}

func (GoalStarted) sessionEvent()    {}
func (AssistantText) sessionEvent()  {}
func (ToolActivity) sessionEvent()   {}
func (EngineEvent) sessionEvent()    {}
func (QuestionAsked) sessionEvent()  {}
func (QuestionClosed) sessionEvent() {}
func (GoalFinished) sessionEvent()   {}

// Snapshot is the state of a session when a subscriber joined.
type Snapshot struct {
	// Events is everything that happened so far, oldest first.
	Events []Event
	// Running reports whether a goal is running.
	Running bool
}

// subscriber delivers events in order on its own goroutine, so that a slow
// interface never holds up a goal.
type subscriber struct {
	mu       sync.Mutex
	queue    []Event
	draining bool
	wake     chan struct{}
	quit     chan struct{}
	stopOnce sync.Once
}

func newSubscriber() *subscriber {
	return &subscriber{wake: make(chan struct{}, 1), quit: make(chan struct{})}
}

func (s *subscriber) push(ev Event) {
	s.mu.Lock()
	s.queue = append(s.queue, ev)
	s.mu.Unlock()
	s.signal()
}

// drain ends the subscriber once it has delivered what it holds.
func (s *subscriber) drain() {
	s.mu.Lock()
	s.draining = true
	s.mu.Unlock()
	s.signal()
}

func (s *subscriber) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *subscriber) stop() {
	s.stopOnce.Do(func() { close(s.quit) })
}

func (s *subscriber) deliver(fn func(Event)) {
	for {
		s.mu.Lock()
		batch, draining := s.queue, s.draining
		s.queue = nil
		s.mu.Unlock()
		for _, ev := range batch {
			select {
			case <-s.quit:
				return
			default:
				fn(ev)
			}
		}
		if len(batch) > 0 {
			continue
		}
		if draining {
			return
		}
		select {
		case <-s.wake:
		case <-s.quit:
			return
		}
	}
}
