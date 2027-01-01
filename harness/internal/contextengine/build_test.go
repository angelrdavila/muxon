package contextengine

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestPrefixHashStableAcrossPhase(t *testing.T) {
	base := TurnInput{
		Goal:          "fix test",
		ToolProtocol:  "native",
		PromptVariant: VariantCompact,
		WorkspaceRoot: t.TempDir(),
		ToolSpecs: []tools.Spec{
			{Name: "read", Description: "read"},
		},
		ContextWindow: 32768,
	}
	h1 := PrefixHashForSession(base)
	base.Phase = tools.PhasePlanning
	h2 := PrefixHashForSession(base)
	if h1 != h2 {
		t.Fatalf("phase change should not affect prefix hash: %s vs %s", h1, h2)
	}
}

func TestBuildTurnKeepsGoalAfterHistory(t *testing.T) {
	out := BuildTurn(TurnInput{
		Goal: "where is the loop?",
		History: []provider.Message{
			{Role: "user", Content: "hello"},
			{Role: "assistant", Content: "Hi."},
			{Role: "tool", Name: "read", Content: "package director"},
		},
		ToolProtocol:  "native",
		ContextWindow: 32768,
	})
	var saw bool
	for _, m := range out.Messages {
		if m.Role == "user" && m.Content == "where is the loop?" {
			saw = true
		}
	}
	if !saw {
		t.Fatal("BuildTurn() messages missing current goal")
	}
	if strings.Count(messageText(out.Messages), "where is the loop?") != 1 {
		t.Fatalf("BuildTurn() duplicated the goal")
	}
}

func TestBuildTurnSendsAMarkedGoalOnce(t *testing.T) {
	for _, protocol := range []string{"native", "two_step"} {
		out := BuildTurn(TurnInput{
			Goal: "where is the loop?",
			History: []provider.Message{
				{Role: "user", Content: "where is the loop?\n[No picture here: it is gone]", Goal: true},
				{Role: "assistant", Content: "Let me look."},
				{Role: "tool", Name: "read", Content: "package director"},
			},
			ToolProtocol:  protocol,
			ContextWindow: 32768,
		})
		if n := strings.Count(messageText(out.Messages), "where is the loop?"); n != 1 {
			t.Errorf("%s: the goal is there %d times, want once", protocol, n)
		}
		last := out.Messages[len(out.Messages)-1].Content
		if !strings.HasPrefix(last, "Active: ") || (protocol == "two_step") != strings.Contains(last, "Step-2") {
			t.Errorf("%s: the last message is %q", protocol, last)
		}
	}
}

func messageText(msgs []provider.Message) string {
	var b strings.Builder
	for _, m := range msgs {
		b.WriteString(m.Content)
		b.WriteByte('\n')
	}
	return b.String()
}

func TestBuildTurnShowsRoundsAndActiveTools(t *testing.T) {
	specs := []tools.Spec{
		{Name: "read", Description: "read"},
		{Name: "write", Description: "write"},
		{Name: "list", Description: "list"},
		{Name: "zorp", Description: "zorp"},
	}
	below := BuildTurn(TurnInput{
		Goal:          "fix it",
		ToolProtocol:  "native",
		ToolSpecs:     specs,
		ContextWindow: 32768,
		Phase:         tools.PhaseEditing,
		ToolRounds:    31,
		MaxToolRounds: 40,
	})
	text := messageText(below.Messages)
	if !strings.Contains(text, "Tool rounds: 31/40") {
		t.Fatalf("tail missing rounds: %s", text)
	}
	if strings.Contains(text, "near the tool round limit") {
		t.Fatalf("wrap-up appeared before the threshold: %s", text)
	}
	if !strings.Contains(text, "Active: read, write, list\n") {
		t.Fatalf("active tools = %s", text)
	}
	above := BuildTurn(TurnInput{
		Goal:          "fix it",
		ToolProtocol:  "native",
		ToolSpecs:     specs,
		ContextWindow: 32768,
		Phase:         tools.PhaseEditing,
		ToolRounds:    32,
		MaxToolRounds: 40,
	})
	if !strings.Contains(messageText(above.Messages), wrapUpNudge) {
		t.Fatal("wrap-up missing at 32/40")
	}
	if wrapUpAt(10) != 5 {
		t.Fatalf("wrapUpAt(10) = %d, want 5", wrapUpAt(10))
	}
}

func TestParallelCatalogChangesPrefix(t *testing.T) {
	in := TurnInput{
		Goal:          "fix it",
		ToolProtocol:  "native",
		ToolSpecs:     []tools.Spec{{Name: "read", Description: "read"}},
		ContextWindow: 32768,
	}
	off := messageText(BuildTurn(in).Messages)
	if !strings.Contains(off, "call one tool per turn") {
		t.Fatalf("catalog = %s", off)
	}
	h1 := PrefixHashForSession(in)
	if PrefixHashForSession(in) != h1 {
		t.Fatal("prefix hash changed with the same parallel flag")
	}
	in.Parallel = true
	on := messageText(BuildTurn(in).Messages)
	if !strings.Contains(on, "up to 8 independent tools") {
		t.Fatalf("parallel catalog = %s", on)
	}
	if PrefixHashForSession(in) == h1 {
		t.Fatal("turning parallel on left the prefix hash unchanged")
	}
}

func TestPrefixHashStableSameSession(t *testing.T) {
	dir := t.TempDir()
	in := TurnInput{
		Goal:          "fix TestSum",
		ToolProtocol:  "native",
		WorkspaceRoot: dir,
		ToolSpecs:     []tools.Spec{{Name: "read", Description: "r"}},
		ContextWindow: 32768,
	}
	h1 := PrefixHashForSession(in)
	in.Phase = tools.PhasePlanning
	h2 := PrefixHashForSession(in)
	if h1 != h2 {
		t.Fatalf("expected stable prefix in session: %s vs %s", h1, h2)
	}
}
