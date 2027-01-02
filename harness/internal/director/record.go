package director

import (
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"unicode/utf8"

	"github.com/angelrdavila/muxon/harness/internal/contextengine"
	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

// warnDB logs a failed write to the database. It says nothing about a chat that is not
// there: either starting it failed, which was logged, or the user deleted the session, and
// then the goal ends with [ErrDeleted].
func warnDB(err error) {
	if err != nil && !errors.Is(err, db.ErrNoSession) {
		slog.Error("database write", "err", err)
	}
}

func eventKind(ev observability.Event) (string, bool) {
	switch ev.Type {
	case "state.transition":
		return "state", true
	case "loop.detected":
		return "loop", true
	case "verify.run":
		return "verify", true
	case "goal.start":
		return "goal", true
	case "model.call":
		return db.ContextKind, ev.ContextTokens() > 0
	default:
		return "", false
	}
}

func historyChanged(before, after []provider.Message) bool {
	if len(before) != len(after) {
		return true
	}
	for i := range before {
		if before[i].Role != after[i].Role || before[i].Content != after[i].Content {
			return true
		}
	}
	return false
}

func storedMessage(msg provider.Message) db.Message {
	var calls json.RawMessage
	if len(msg.ToolCalls) > 0 {
		calls, _ = json.Marshal(storableCalls(msg.ToolCalls))
	}
	var images json.RawMessage
	if len(msg.Images) > 0 {
		images, _ = json.Marshal(msg.Images)
	}
	return db.Message{
		Role:       msg.Role,
		Content:    msg.Content,
		ToolCallID: msg.ToolCallID,
		Name:       msg.Name,
		ToolCalls:  calls,
		Images:     images,
	}
}

// storableCalls returns calls with invalid JSON arguments quoted as a string.
// Models do send such arguments, and one would make the whole record unusable.
func storableCalls(calls []provider.ToolCall) []provider.ToolCall {
	out := append([]provider.ToolCall(nil), calls...)
	for i := range out {
		out[i].Arguments = storableArgs(out[i].Arguments)
	}
	return out
}

func storableArgs(args json.RawMessage) json.RawMessage {
	if len(args) == 0 || json.Valid(args) {
		return args
	}
	quoted, err := json.Marshal(string(args))
	if err != nil {
		return nil
	}
	return quoted
}

func storedRequest(turn contextengine.TurnOutput) json.RawMessage {
	messages := append([]provider.Message(nil), turn.Messages...)
	for i := range messages {
		messages[i].ToolCalls = storableCalls(messages[i].ToolCalls)
		messages[i].Replay = nil
	}
	raw, err := json.Marshal(struct {
		Messages []provider.Message `json:"messages"`
		Tools    []provider.ToolDef `json:"tools,omitempty"`
	}{Messages: messages, Tools: turn.Tools})
	if err != nil || len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	return raw
}

// recordChatLog writes to the log of a chat. Of an address in errText it keeps only the
// site, also when a server quotes the conversation in an error.
func recordChatLog(database *db.DB, chatID, level, message, source, errText string) {
	warnDB(database.RecordLog(chatID, db.Log{
		Level:   level,
		Message: message,
		Source:  source,
		Error:   clipLog(security.OnlySites(errText)),
	}))
}

// toolFailureText is the stored reason for a failed model or tool-call turn. Of an address
// in the words of the model it has only the site.
func toolFailureText(err error, resp provider.Response) string {
	var b strings.Builder
	if err != nil {
		b.WriteString(err.Error())
	}
	if names := toolNames(resp.ToolCalls); names != "" {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("calls: ")
		b.WriteString(names)
	}
	if text := strings.TrimSpace(resp.Text); text != "" {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("model text: ")
		b.WriteString(security.OnlySites(text))
	}
	return b.String()
}

func toolNames(calls []provider.ToolCall) string {
	if len(calls) == 0 {
		return ""
	}
	names := make([]string, 0, len(calls))
	for _, call := range calls {
		if call.Name != "" {
			names = append(names, call.Name)
		}
	}
	return strings.Join(names, ", ")
}

// traceText prepares workspace content for the local trace.
func traceText(s string) string {
	return clipLog(security.RedactSecrets(s))
}

func clipLog(s string) string {
	const max = 4096
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	if cut == 0 {
		cut = max
	}
	return s[:cut] + "…"
}

func storedResponse(resp provider.Response, callErr error) json.RawMessage {
	body := struct {
		Text         string              `json:"text,omitempty"`
		ToolCalls    []provider.ToolCall `json:"tool_calls,omitempty"`
		FinishReason string              `json:"finish_reason,omitempty"`
		Usage        provider.Usage      `json:"usage"`
		Error        string              `json:"error,omitempty"`
	}{
		Text:         resp.Text,
		ToolCalls:    storableCalls(resp.ToolCalls),
		FinishReason: resp.FinishReason,
		Usage:        resp.Usage,
	}
	if callErr != nil {
		body.Error = callErr.Error()
	}
	raw, err := json.Marshal(body)
	if err != nil || len(raw) == 0 {
		return json.RawMessage(`{}`)
	}
	return raw
}
