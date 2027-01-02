package director

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// harnessName marks stored user messages that muxon wrote, such as a failed check.
const harnessName = "muxon"

// PastMessage is one message of a saved conversation.
type PastMessage struct {
	provider.Message
	// FromHarness is set for a user message that muxon wrote.
	FromHarness bool
}

// ErrDeleted means that the user deleted the session, which can happen in another muxon
// while this one has it open.
var ErrDeleted = errors.New("this session was deleted, so it can't go on; start a new one")

var deletedOutcome = Outcome{State: StateFailed, Reason: "session_deleted", ExitCode: 1}

// PastSession is a saved conversation.
type PastSession struct {
	// ChatID is for [Config.ChatID].
	ChatID   string
	Messages []PastMessage
	// State is how the last run ended. It is empty when muxon was stopped.
	State string
	// Context is the last model call that tells how full the context is. It is empty if
	// none is stored.
	Context observability.Event
}

// LoadSession reads the conversation of an earlier session, ready to continue. It returns
// [ErrDeleted] for a session that is only still listed because files of it are left.
func LoadSession(workspace, sessionID string) (PastSession, error) {
	database, err := db.OpenFor(workspace)
	if err != nil {
		return PastSession{}, err
	}
	defer database.Close()
	saved, err := database.Transcript(workspace, sessionID)
	if err != nil {
		return PastSession{}, fmt.Errorf("load session %s: %w", sessionID, err)
	}
	if saved.Outcome == db.DeletedOutcome {
		return PastSession{}, ErrDeleted
	}
	past := PastSession{ChatID: saved.ChatID, State: saved.Outcome}
	if len(saved.Context) > 0 {
		if err := json.Unmarshal(saved.Context, &past.Context); err != nil {
			slog.Warn("the context of a saved session can't be read", "session", sessionID, "err", err)
			past.Context = observability.Event{}
		}
	}
	for _, row := range saved.Messages {
		msg := PastMessage{Message: provider.Message{Role: row.Role, Content: row.Content, ToolCallID: row.ToolCallID, Name: row.Name}}
		if row.Role == "user" {
			msg.FromHarness = row.Name == harnessName
			msg.Name = ""
		}
		if len(row.ToolCalls) > 0 {
			if err := json.Unmarshal(row.ToolCalls, &msg.ToolCalls); err != nil {
				return PastSession{}, fmt.Errorf("load session %s: tool calls: %w", sessionID, err)
			}
			for i := range msg.ToolCalls {
				msg.ToolCalls[i].Arguments = originalArgs(msg.ToolCalls[i].Arguments)
			}
		}
		if len(row.Images) > 0 {
			if err := json.Unmarshal(row.Images, &msg.Images); err != nil {
				return PastSession{}, fmt.Errorf("load session %s: pictures: %w", sessionID, err)
			}
		}
		past.Messages = append(past.Messages, msg)
	}
	past.Messages = answerOpenCalls(past.Messages)
	return past, nil
}

// originalArgs reverses storableArgs for the arguments that models send, which are
// objects or broken JSON.
func originalArgs(args json.RawMessage) json.RawMessage {
	var text string
	if json.Unmarshal(args, &text) == nil && !json.Valid([]byte(text)) {
		return json.RawMessage(text)
	}
	return args
}

// answerOpenCalls adds a result for every tool call that muxon was stopped in.
// Providers refuse a conversation in which a call has none.
func answerOpenCalls(msgs []PastMessage) []PastMessage {
	var out []PastMessage
	for i := 0; i < len(msgs); i++ {
		out = append(out, msgs[i])
		calls := msgs[i].ToolCalls
		answered := 0
		for answered < len(calls) && i+1 < len(msgs) && msgs[i+1].Role == "tool" {
			i++
			answered++
			out = append(out, msgs[i])
		}
		for _, call := range calls[answered:] {
			out = append(out, PastMessage{Message: provider.Message{
				Role: "tool", ToolCallID: call.ID, Name: call.Name,
				Content: "no result: muxon was stopped during this call",
			}})
		}
	}
	return out
}

// ClearSession makes a later resume start after this point.
func ClearSession(workspace, sessionID string) error {
	return appendToSession(workspace, sessionID, db.Message{Role: db.ClearedRole})
}

// UndoResult is what [Undo] did.
type UndoResult struct {
	tools.UndoResult
	// Note tells the model about it. The caller adds it to the conversation.
	Note provider.Message
}

// NextUndo returns what [Undo] would do. It changes nothing.
func NextUndo(workspace, sessionID string) (tools.UndoResult, error) {
	return checkpoint.New(workspace, sessionID).NextUndo()
}

// Undo reverts the newest batch of file changes of a session.
func Undo(workspace, sessionID string) (UndoResult, error) {
	undone, err := checkpoint.New(workspace, sessionID).Undo()
	if err != nil {
		return UndoResult{}, err
	}
	res := UndoResult{UndoResult: undone}
	if len(res.Restored) == 0 {
		return res, nil
	}
	res.Note = provider.Message{Role: "user", Content: "I undid your latest file changes. These files are as they were before: " + strings.Join(res.Restored, ", ")}
	stored := storedMessage(res.Note)
	stored.Name = harnessName
	warnDB(appendToSession(workspace, sessionID, stored))
	return res, nil
}

func appendToSession(workspace, sessionID string, msg db.Message) error {
	database, err := db.OpenFor(workspace)
	if err != nil {
		return err
	}
	defer database.Close()
	return database.AppendToSession(workspace, sessionID, []db.Message{msg})
}

// chatDeleted reports whether a chat that was stored is not there any more. An empty id
// means that it was never stored.
func chatDeleted(database *db.DB, chatID string) bool {
	return chatID != "" && errors.Is(database.CheckChat(chatID), db.ErrNoSession)
}

// removeDeleted removes what a goal wrote for its session after the user deleted that,
// unless the session was started over since.
func removeDeleted(ctx context.Context, database *db.DB, chatID, workspace, sessionID string) {
	if !chatDeleted(database, chatID) {
		return
	}
	ctx = context.WithoutCancel(ctx)
	if now, err := database.ChatID(ctx, workspace, sessionID); now != chatID && !errors.Is(err, db.ErrNoSession) {
		return
	}
	if err := session.Delete(ctx, workspace, sessionID); err != nil {
		slog.Warn("a deleted session left files behind", "err", err)
	}
}
