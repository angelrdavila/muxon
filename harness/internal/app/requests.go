package app

import (
	"context"
	"errors"
	"strconv"

	"github.com/angelrdavila/muxon/harness/internal/tools"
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
	// NoProject is set in a chat without a project, whose folder muxon made.
	NoProject bool
}

// SiteAsked is sent when the goal waits for a decision about a site that the model
// wants to open. [Session.Decide] with the same ID continues it.
type SiteAsked struct {
	ID string
	tools.SiteRequest
}

// RequestClosed is sent when a [QuestionAsked], [CommandAsked] or [SiteAsked] was
// answered or its goal was cancelled.
type RequestClosed struct {
	ID string
	// Answer is [AllowAllLabel] when the request was approved because the user turned
	// auto mode on. Otherwise it is empty.
	Answer string
}

// request waits for an answer.
type request[T any] struct {
	answers chan T
	// auto is the answer once auto mode is on. Nil leaves the request to the user.
	auto *T
}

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
	return ask(ctx, s, s.questions, nil, func(id string) Event {
		return QuestionAsked{ID: id, Text: text, Choices: append([]string(nil), choices...)}
	})
}

func (s *Session) askCommand(ctx context.Context, req tools.CommandRequest) (tools.Answer, error) {
	return ask(ctx, s, s.decisions, autoAnswer(req.MayAllowAll), func(id string) Event {
		return CommandAsked{ID: id, CommandRequest: req, NoProject: s.NoProject()}
	})
}

func (s *Session) askSite(ctx context.Context, req tools.SiteRequest) (tools.Answer, error) {
	return ask(ctx, s, s.decisions, autoAnswer(req.MayAllowAll), func(id string) Event {
		return SiteAsked{ID: id, SiteRequest: req}
	})
}

// autoAnswer is what auto mode answers to a request that offers it.
func autoAnswer(mayAllowAll bool) *tools.Answer {
	if !mayAllowAll {
		return nil
	}
	return &tools.Answer{Decision: tools.AllowOnce}
}

// ask opens a request in open and waits until the user replies or ctx ends. It returns
// auto instead when that is set and auto mode was turned on in the meantime.
func ask[T any](ctx context.Context, s *Session, open map[string]request[T], auto *T, event func(id string) Event) (T, error) {
	answers := make(chan T, 1)
	s.mu.Lock()
	if auto != nil && s.approvals.Auto() {
		s.mu.Unlock()
		return *auto, nil
	}
	s.requests++
	id := strconv.Itoa(s.requests)
	open[id] = request[T]{answers: answers, auto: auto}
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

func reply[T any](s *Session, open map[string]request[T], id string, answer T) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, waiting := open[id]; !waiting {
		return ErrRequestClosed
	}
	closeLocked(s, open, answer, RequestClosed{ID: id})
	return nil
}

// closeLocked gives answer to the open request that closed names.
func closeLocked[T any](s *Session, open map[string]request[T], answer T, closed RequestClosed) {
	open[closed.ID].answers <- answer
	delete(open, closed.ID)
	s.emitLocked(closed)
}
