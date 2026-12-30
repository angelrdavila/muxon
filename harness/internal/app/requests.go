package app

import (
	"context"
	"errors"
	"strconv"

	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

// ErrRequestClosed is returned when nothing waits for that answer, because it was
// already given or the goal has ended.
var ErrRequestClosed = errors.New("this request is no longer open")

// QuestionAsked is sent when the goal waits for a text answer. [Session.Answer]
// with the same ID continues it.
type QuestionAsked struct {
	ID   string
	Text string
	// Choices are answers to offer. The user may also give another one.
	Choices []string
}

// CommandAsked is sent when the goal waits for a decision about a command.
// [Session.Decide] with the same ID continues it.
type CommandAsked struct {
	ID string
	tools.CommandRequest
}

// SiteAsked is sent when the goal waits for a decision about a site that the model
// wants to open. [Session.Decide] with the same ID continues it.
type SiteAsked struct {
	ID string
	tools.SiteRequest
}

// RequestClosed is sent when a [QuestionAsked], [CommandAsked] or [SiteAsked] was
// answered or its goal was cancelled.
type RequestClosed struct{ ID string }

func (QuestionAsked) sessionEvent() {}
func (CommandAsked) sessionEvent()  {}
func (SiteAsked) sessionEvent()     {}
func (RequestClosed) sessionEvent() {}

// Answer replies to the open [QuestionAsked] with that ID.
func (s *Session) Answer(id, answer string) error {
	return reply(s, s.questions, id, answer)
}

// Decide replies to the open [CommandAsked] or [SiteAsked] with that ID.
func (s *Session) Decide(id string, answer tools.Answer) error {
	return reply(s, s.decisions, id, answer)
}

func (s *Session) askUser(ctx context.Context, text string, choices []string) (string, error) {
	return ask(ctx, s, s.questions, func(id string) Event {
		return QuestionAsked{ID: id, Text: text, Choices: append([]string(nil), choices...)}
	})
}

func (s *Session) askCommand(ctx context.Context, req tools.CommandRequest) (tools.Answer, error) {
	return ask(ctx, s, s.decisions, func(id string) Event {
		return CommandAsked{ID: id, CommandRequest: req}
	})
}

func (s *Session) askSite(ctx context.Context, req tools.SiteRequest) (tools.Answer, error) {
	return ask(ctx, s, s.decisions, func(id string) Event {
		return SiteAsked{ID: id, SiteRequest: req}
	})
}

// ask opens a request in open and waits until the user replies or ctx ends.
func ask[T any](ctx context.Context, s *Session, open map[string]chan T, event func(id string) Event) (T, error) {
	answers := make(chan T, 1)
	s.mu.Lock()
	s.requests++
	id := strconv.Itoa(s.requests)
	open[id] = answers
	s.emitLocked(event(id))
	s.mu.Unlock()
	select {
	case answer := <-answers:
		return answer, nil
	case <-ctx.Done():
		s.mu.Lock()
		defer s.mu.Unlock()
		if _, waiting := open[id]; waiting {
			delete(open, id)
			s.emitLocked(RequestClosed{ID: id})
		}
		var none T
		return none, ctx.Err()
	}
}

func reply[T any](s *Session, open map[string]chan T, id string, answer T) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	answers, waiting := open[id]
	if !waiting {
		return ErrRequestClosed
	}
	delete(open, id)
	answers <- answer
	s.emitLocked(RequestClosed{ID: id})
	return nil
}
