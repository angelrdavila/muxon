package app

import (
	"cmp"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

// Event is one change in a session: a [GoalStarted], [GoalPictures], [AssistantDelta],
// [AssistantText], [ToolActivity], [EngineEvent], [CheckStarted], [CheckFinished],
// [QuestionAsked], [CommandAsked], [SiteAsked], [RequestClosed], [PreviewOpened], [FolderShared], [CommandWaits],
// [WorktreeOpened], [WorktreeSetup], [AutoPaused], [ContextRestored] or [GoalFinished]. Events are plain data
// and are not changed after they are sent.
type Event interface{ sessionEvent() }

// GoalStarted is sent when a goal begins to run.
type GoalStarted struct {
	Text string
	// ProviderID and Model are what the goal starts with. They are empty for a goal of
	// an earlier session.
	ProviderID, Model string
}

// AssistantText is one complete text from the model.
type AssistantText struct{ Text string }

// AssistantDelta is a piece of a reply while the model writes it. Its last piece has
// Reset set: drop the pieces, because the complete [AssistantText] follows or the
// reply was not meant to be read. A [Snapshot] holds the pieces so far as one.
type AssistantDelta struct{ provider.Delta }

// ToolActivity is sent before a tool runs and again, with the same ID and Done set,
// after it. The ID is unique in the session.
type ToolActivity struct{ director.ToolActivity }

// EngineEvent is a step of the engine, such as a check or a model call.
type EngineEvent struct{ observability.Event }

// ContextRestored is the last model call of an earlier session that tells how full the
// context is, for [Usage.ShowContext].
type ContextRestored struct{ observability.Event }

// CheckStarted is sent before a check of the work, which can take minutes. A
// [CheckFinished] follows, unless the goal ends first.
type CheckStarted struct {
	Command []string
	// At is when the check started.
	At time.Time
}

// CheckFinished is a check of the work, with its output. The [EngineEvent] of the same
// check comes before it.
type CheckFinished struct{ verifier.Result }

// GoalFinished is the last event of a goal.
type GoalFinished struct {
	Outcome director.Outcome
	// Error is set when the goal ended because something went wrong.
	Error string
}

func (GoalStarted) sessionEvent()     {}
func (AssistantText) sessionEvent()   {}
func (AssistantDelta) sessionEvent()  {}
func (ToolActivity) sessionEvent()    {}
func (EngineEvent) sessionEvent()     {}
func (ContextRestored) sessionEvent() {}
func (CheckStarted) sessionEvent()    {}
func (CheckFinished) sessionEvent()   {}
func (GoalFinished) sessionEvent()    {}

// Snapshot is the state of a session when a subscriber joined.
type Snapshot struct {
	// Events is everything that happened so far, oldest first.
	Events []Event
	// Running reports whether a goal is running.
	Running bool
	// Reply is what the model has written of the reply it is working on.
	Reply provider.Delta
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

// Join adds the next piece to the pieces so far.
func Join(sofar, next provider.Delta) provider.Delta {
	if next.Reset {
		return provider.Delta{}
	}
	return provider.Delta{Text: sofar.Text + next.Text, Reasoning: sofar.Reasoning + next.Reasoning, Tool: cmp.Or(next.Tool, sofar.Tool)}
}
