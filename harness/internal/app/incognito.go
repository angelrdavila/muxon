package app

import (
	"context"
	"log/slog"

	"github.com/angelrdavila/muxon/harness/internal/incognito"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

// Incognito is what the user calls a chat of which nothing is kept.
const Incognito = "Incognito"

// NewIncognitoFolder makes the folder of a new incognito chat, which starts with [NewSession] and
// is deleted by [Session.Close]. It also deletes what such chats left behind when muxon crashed.
func NewIncognitoFolder() (*ChatFolder, error) {
	SweepIncognito()
	id := session.NewID()
	folder, err := incognito.New(id)
	if err != nil {
		return nil, err
	}
	return &ChatFolder{Folder: folder.Files(), id: id, incognito: folder}, nil
}

// SweepIncognito deletes what incognito chats left behind when muxon crashed. Every interface
// calls it when it starts. The log says no more than that it failed, because the names of files
// can say what the chat was about.
func SweepIncognito() {
	if incognito.Sweep() != nil {
		slog.Warn("something of an earlier incognito chat is still there")
	}
}

// IncognitoOpen reports whether an incognito chat is open in this program.
func IncognitoOpen() bool { return incognito.Active() }

// OnIncognito is [incognito.OnChange].
func OnIncognito(fn func(active bool)) { incognito.OnChange(fn) }

// LogHandler is [incognito.LogHandler], for an interface that keeps its log in a file.
func LogHandler(next slog.Handler) slog.Handler { return incognito.LogHandler(next) }

// IsIncognito reports whether the chat is one of which nothing is kept.
func (c *ChatFolder) IsIncognito() bool { return c != nil && c.incognito != nil }

// Incognito reports whether nothing of the session is kept after [Session.Close].
func (s *Session) Incognito() bool { return s.opt.NoProject.IsIncognito() }

// Left is why [Session.Close] could not delete everything of an incognito chat. muxon tries again
// when it starts the next time.
func (s *Session) Left() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.left
}

func (s *Session) describeIncognito() string {
	return "This is an incognito chat. muxon keeps nothing of it: when you close it, the conversation and its folder, " + s.opt.Workspace +
		", are deleted. Messages still go to the model provider, and changes outside of that folder stay."
}

// Closing says what a question has to tell the user before [Session.Close], or is empty if
// nothing that the user may want is lost. That is only so for the files of an incognito chat.
func (s *Session) Closing(ctx context.Context) string {
	if !s.Incognito() {
		return ""
	}
	count, err := s.opt.NoProject.files(ctx)
	if err != nil {
		return "muxon can't tell which files are in the folder of this chat: " + err.Error() + "\n\nIt is deleted for good when you close the chat: " + s.opt.Workspace
	}
	files := describeFiles(count)
	if files == "" {
		return ""
	}
	return "Closing this incognito chat deletes " + files + " for good: " + s.opt.Workspace + "\n\nKeep it open to copy what you need first."
}
