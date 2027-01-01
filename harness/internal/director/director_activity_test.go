package director

import (
	"encoding/json"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func TestToolActivityIDsTellCallsApart(t *testing.T) {
	t.Parallel()
	list := func(id string) provider.ToolCall {
		return provider.ToolCall{ID: id, Name: "list", Arguments: json.RawMessage(`{"path":"."}`)}
	}
	finish := provider.ToolCall{ID: "same", Name: "finish", Arguments: json.RawMessage(`{"summary":"done"}`)}
	script := []provider.Response{
		{ToolCalls: []provider.ToolCall{list("same"), list("same")}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{list(""), list("")}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{finish, list("same")}, FinishReason: "tool_calls"},
	}
	started, done := map[string]string{}, map[string]string{}
	runIn(t, t.TempDir(), script, func(cfg *Config) {
		cfg.OnTool = func(act ToolActivity) {
			seen := started
			if act.Done {
				seen = done
				if started[act.ID] != act.Name {
					t.Errorf("%s %q ended without its start", act.Name, act.ID)
				}
			}
			if _, repeated := seen[act.ID]; repeated || act.ID == "" {
				t.Errorf("ID %q of %s is empty or used twice", act.ID, act.Name)
			}
			seen[act.ID] = act.Name
		}
	})
	if len(started) != 6 || len(done) != 6 {
		t.Errorf("%d calls started and %d ended, want 6", len(started), len(done))
	}
}
