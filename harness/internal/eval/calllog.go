package eval

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

const callLogFile = "calls.jsonl"

// LoggedCall is one model call as it was made. Same is how many messages at the
// start of the prompt equal those of the previous call; Messages holds the rest.
type LoggedCall struct {
	N          int               `json:"n"`
	Role       string            `json:"role,omitempty"`
	Model      string            `json:"model"`
	StartedAt  time.Time         `json:"started_at"`
	DurationMS int64             `json:"duration_ms"`
	Same       int               `json:"same,omitempty"`
	Messages   []LoggedMessage   `json:"messages"`
	Tools      []LoggedTool      `json:"tools,omitempty"`
	Format     string            `json:"format,omitempty"`
	MaxOutput  int               `json:"max_output,omitempty"`
	Reasoning  string            `json:"reasoning,omitempty"`
	Text       string            `json:"text,omitempty"`
	ToolCalls  []LoggedToolCall  `json:"tool_calls,omitempty"`
	Finish     string            `json:"finish,omitempty"`
	Usage      LoggedTokenCounts `json:"usage"`
	Error      string            `json:"error,omitempty"`
}

// LoggedMessage is one prompt message.
type LoggedMessage struct {
	Role      string           `json:"role"`
	Name      string           `json:"name,omitempty"`
	Text      string           `json:"text,omitempty"`
	ToolCalls []LoggedToolCall `json:"tool_calls,omitempty"`
}

// LoggedTool is a tool offered to the model. It is logged when the list changes.
type LoggedTool struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  string `json:"parameters,omitempty"`
}

// LoggedToolCall keeps the arguments as text, because a model can write
// arguments that are not JSON.
type LoggedToolCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// LoggedTokenCounts is what one call used.
type LoggedTokenCounts struct {
	Input     int `json:"input"`
	Output    int `json:"output"`
	Cached    int `json:"cached,omitempty"`
	Reasoning int `json:"reasoning,omitempty"`
}

// callLogger writes every call of a provider to a file as soon as it ends, so a
// run that is killed keeps its log.
type callLogger struct {
	provider.Provider
	path     string
	mu       sync.Mutex
	n        int
	messages []LoggedMessage
	tools    []LoggedTool
	err      error
}

func newCallLogger(base provider.Provider, dir string) *callLogger {
	return &callLogger{Provider: base, path: filepath.Join(dir, callLogFile)}
}

// Complete implements provider.Provider.
func (l *callLogger) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	started := time.Now()
	resp, err := l.Provider.Complete(ctx, req)
	l.log(req, resp, err, started)
	return resp, err
}

func (l *callLogger) log(req provider.Request, resp provider.Response, callErr error, started time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.n++
	messages, tools := loggedMessages(req.Messages), loggedTools(req.Tools)
	same := 0
	for same < len(messages) && same < len(l.messages) && reflect.DeepEqual(messages[same], l.messages[same]) {
		same++
	}
	call := LoggedCall{
		N: l.n, Role: req.Call.Role, Model: req.ModelID, StartedAt: started.UTC(), DurationMS: time.Since(started).Milliseconds(),
		Same: same, Messages: messages[same:], Format: string(req.ResponseFormat.Kind), MaxOutput: req.MaxOutputTokens,
		Reasoning: resp.Reasoning, Text: resp.Text, ToolCalls: loggedCalls(resp.ToolCalls), Finish: resp.FinishReason,
		Usage: LoggedTokenCounts{
			Input: resp.Usage.InputTokens, Output: resp.Usage.OutputTokens,
			Cached: resp.Usage.CachedTokens, Reasoning: resp.Usage.ReasoningTokens,
		},
	}
	if !reflect.DeepEqual(tools, l.tools) {
		call.Tools = tools
	}
	if callErr != nil {
		call.Error = callErr.Error()
	}
	l.messages, l.tools = messages, tools
	if err := appendCall(l.path, call); err != nil && l.err == nil {
		l.err = fmt.Errorf("write call log: %w", err)
	}
}

func (l *callLogger) failure() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.err
}

func appendCall(path string, call LoggedCall) error {
	line, err := json.Marshal(call)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600) //nolint:gosec // G304: fixed name in the run's artifact directory
	if err != nil {
		return err
	}
	_, err = f.WriteString(security.RedactSecrets(string(line)) + "\n")
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	return err
}

func loggedMessages(messages []provider.Message) []LoggedMessage {
	out := make([]LoggedMessage, 0, len(messages))
	for _, msg := range messages {
		out = append(out, LoggedMessage{Role: msg.Role, Name: msg.Name, Text: msg.Content, ToolCalls: loggedCalls(msg.ToolCalls)})
	}
	return out
}

func loggedTools(tools []provider.ToolDef) []LoggedTool {
	var out []LoggedTool
	for _, tool := range tools {
		out = append(out, LoggedTool{Name: tool.Name, Description: tool.Description, Parameters: string(tool.Parameters)})
	}
	return out
}

func loggedCalls(calls []provider.ToolCall) []LoggedToolCall {
	var out []LoggedToolCall
	for _, call := range calls {
		out = append(out, LoggedToolCall{Name: call.Name, Arguments: string(call.Arguments)})
	}
	return out
}

// loadCalls reads a call log. A trial that made no model call has none.
func loadCalls(dir string) ([]LoggedCall, error) {
	f, err := os.Open(filepath.Join(dir, callLogFile)) //nolint:gosec // G304: fixed name in an operator-chosen run
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	var calls []LoggedCall
	reader := bufio.NewReader(f)
	for {
		line, readErr := reader.ReadString('\n')
		if strings.TrimSpace(line) != "" {
			var call LoggedCall
			if err := json.Unmarshal([]byte(line), &call); err != nil {
				return calls, fmt.Errorf("call %d of %s: %w", len(calls)+1, callLogFile, err)
			}
			calls = append(calls, call)
		}
		if readErr != nil {
			return calls, nil
		}
	}
}
