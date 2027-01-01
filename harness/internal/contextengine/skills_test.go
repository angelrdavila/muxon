package contextengine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/skills"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func testSkills(n, description int) []skills.Skill {
	var all []skills.Skill
	for i := range n {
		all = append(all, skills.Skill{Name: fmt.Sprintf("skill-%03d", i), Description: strings.Repeat("é", description)})
	}
	return all
}

func TestSkillPromptGolden(t *testing.T) {
	all := []skills.Skill{
		{Name: "release", Description: "Cut a release", Body: "# Release\n\nTag it.", Source: ".muxon/skills/release/SKILL.md"},
		{Name: "zorp", Description: "Zorp it", Body: "Zorp.", Source: skills.BuiltIn},
	}
	got := skillCatalog(all, TurnInputBudget(32768)) + "\n" + skillMessages(all)[0].Content + "\n"
	golden := filepath.Join("..", "..", "testdata", "prompts", "skills.golden")
	if os.Getenv("UPDATE_PROMPT_GOLDEN") == "1" {
		if err := os.WriteFile(golden, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("missing golden %s (run UPDATE_PROMPT_GOLDEN=1): %v", golden, err)
	}
	if diff := cmp.Diff(string(want), got); diff != "" {
		t.Errorf("skill prompt changed (-want +got):\n%s", diff)
	}
}

func TestSkillCatalogKeepsToItsShare(t *testing.T) {
	for _, tt := range []struct {
		name           string
		count, about   int
		window         int
		listed         int
		described, cut bool
	}{
		{"a few", 3, 40, 32768, 3, true, false},
		{"long descriptions", 3, 1000, 32768, 3, true, true},
		{"names only", 40, 100, 32768, 40, false, false},
		{"too many", 300, 100, 32768, 0, false, false},
		{"tiny window", 5, 100, 4096, 0, false, false},
		{"large window", 150, 100, 1_000_000, 150, true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			budget := TurnInputBudget(tt.window)
			text := skillCatalog(testSkills(tt.count, tt.about), budget)
			if share := int(float64(budget) * skillNamesSharePct * approxCharsPerToken); len(text) > share && strings.Contains(text, "skill-000") {
				t.Errorf("catalog has %d bytes, share is %d", len(text), share)
			}
			listed := strings.Count(text, "\nskill-")
			if tt.listed > 0 && listed != tt.listed {
				t.Errorf("%d skills listed, want %d", listed, tt.listed)
			}
			if left := tt.count - listed; left > 0 != strings.Contains(text, fmt.Sprintf("(%d more don't fit here.", left)) {
				t.Errorf("%d of %d skills listed, but the catalog says:\n%s", listed, tt.count, text)
			}
			if described := strings.Contains(text, ": é"); described != tt.described || strings.Contains(text, "…") != tt.cut {
				t.Errorf("described = %t, want %t, cut %t:\n%s", described, tt.described, tt.cut, text)
			}
		})
	}
}

func TestPromptWithoutSkillsStaysAsItWas(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	out := BuildTurn(TurnInput{
		Goal: "fix it", ToolProtocol: "native", ContextWindow: 32768, WorkspaceRoot: t.TempDir(),
		ToolSpecs: []tools.Spec{{Name: "read", Description: "read"}},
	})
	if len(out.Messages) != 3 || !strings.Contains(out.Messages[0].Content, "\n\nSkills: (none)\n\n\n") {
		t.Errorf("messages = %+v, want the system prompt with no skills, the phase line and the goal", out.Messages)
	}
	if out.PrefixHash != "5f454f38830c0b4b62edd3cbe4646c1d" {
		t.Errorf("prefix hash = %s, want the one of the rules without skills", out.PrefixHash)
	}
}

func TestLoadedSkillKeepsPrefixAndComesBeforeTheConversation(t *testing.T) {
	all := []skills.Skill{{Name: "zorp", Description: "Zorp it", Body: "Zorp carefully."}}
	in := TurnInput{
		Goal: "zorp", ToolProtocol: "native", ContextWindow: 32768, Skills: all,
		History: []provider.Message{{Role: "user", Content: "zorp"}},
	}
	before := BuildTurn(in)
	in.LoadedSkills = all
	after := BuildTurn(in)
	if before.PrefixHash != after.PrefixHash || before.Messages[0].Content != after.Messages[0].Content {
		t.Error("loading a skill changed the stable prefix")
	}
	if strings.Contains(messageText(before.Messages), "Zorp carefully.") {
		t.Error("the body is in the prompt before the skill is loaded")
	}
	if skill := after.Messages[1]; skill.Role != "user" || !strings.Contains(skill.Content, "Zorp carefully.") || after.Messages[2].Content != "zorp" {
		t.Errorf("messages = %+v, want the skill between the system prompt and the conversation", after.Messages)
	}
	if after.EstimatedInputTokens <= before.EstimatedInputTokens {
		t.Error("the body does not count toward the context budget")
	}
}

func TestLoadedSkillsLeaveLessForTheConversation(t *testing.T) {
	loaded := []skills.Skill{{Name: "zorp", Body: strings.Repeat("a", 7000)}}
	whole, left := HistoryBudget(32768, nil, nil), HistoryBudget(32768, loaded, nil)
	if whole != TurnInputBudget(32768) || whole-left < 2000 || whole-left > 2100 {
		t.Errorf("HistoryBudget() = %d without and %d with a skill of 2000 tokens", whole, left)
	}
	if got := HistoryBudget(100, loaded, nil); got != 1 {
		t.Errorf("HistoryBudget() of a tiny window = %d, want 1", got)
	}
}
