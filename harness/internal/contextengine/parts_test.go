package contextengine

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/skills"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestPartsOfATurn(t *testing.T) {
	t.Parallel()
	base := TurnInput{Goal: "go", ToolProtocol: "native", ContextWindow: 200_000, WorkspaceRoot: t.TempDir()}
	before := BuildTurn(base).Parts
	text := strings.Repeat("zorp ", 700)
	for _, tt := range []struct {
		name string
		edit func(*TurnInput)
		part func(observability.ContextParts) int
	}{
		{"goal", func(in *TurnInput) { in.Goal = text }, func(p observability.ContextParts) int { return p.Conversation }},
		{"tool result", func(in *TurnInput) { in.History = []provider.Message{{Role: "tool", Content: text}} }, func(p observability.ContextParts) int { return p.ToolUse }},
		{"picture", func(in *TurnInput) {
			in.History = []provider.Message{{Role: "user", Images: []provider.Image{{Width: 1000, Height: 1000}}}}
		}, func(p observability.ContextParts) int { return p.Pictures }},
		{"repo map", func(in *TurnInput) { in.RepoMap = bigRepoMap(t) }, func(p observability.ContextParts) int { return p.RepoMap }},
		{"loaded skill", func(in *TurnInput) { in.LoadedSkills = []skills.Skill{{Name: "zorp", Body: text}} }, func(p observability.ContextParts) int { return p.Skills }},
		{"tool", func(in *TurnInput) {
			in.ToolSpecs = []tools.Spec{{Name: "zorp", Parameters: json.RawMessage(`"` + text + `"`)}}
		}, func(p observability.ContextParts) int { return p.Tools }},
	} {
		in := base
		tt.edit(&in)
		after := BuildTurn(in).Parts
		grown := tt.part(after) - tt.part(before)
		if grown < 900 || after.Total()-before.Total() > grown+20 {
			t.Errorf("%s: its part grew by %d, and all by %d", tt.name, grown, after.Total()-before.Total())
		}
	}
}
