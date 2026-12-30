package contextengine

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/index"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/skills"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const wrapUpNudge = "You are near the tool round limit. Finish the current change, then call finish with a summary of what is done and what remains."

// TurnInput builds one model turn.
type TurnInput struct {
	Goal          string
	History       []provider.Message
	ToolProtocol  string
	PromptVariant string
	ToolSpecs     []tools.Spec
	WorkspaceRoot string
	// RepoMap comes from [RepoMap]. Keep it the same for a whole goal: it sits in
	// the system prompt, so a change makes the provider re-read the conversation.
	RepoMap string
	// Skills are the ones the model can load. Keep them the same for a whole goal, like
	// RepoMap.
	Skills []skills.Skill
	// LoadedSkills are sent whole on every turn, so that compaction can't lose them.
	LoadedSkills []skills.Skill
	// DesignFile is the path of the file that says how the project looks, or empty if
	// there is none. Keep it the same for a whole goal, like RepoMap.
	DesignFile string
	// Mockup is the path of the mock-up that the user is looking at, or empty.
	Mockup            string
	Trusted           bool
	Phase             string
	ContextWindow     int
	Estimator         *Estimator
	ToolRounds        int
	MaxToolRounds     int
	Parallel          bool
	DisableCompaction bool
}

// TurnOutput is assembled messages and optional native tools.
type TurnOutput struct {
	Messages             []provider.Message
	Tools                []provider.ToolDef
	PrefixHash           string
	EstimatedInputTokens int
}

const repoMapHeader = "Symbols when this goal started (path:name:line, or only the path if none were found). Lines move after edits.\n"

// RepoMap renders the workspace symbols for the system prompt, ranked for goal.
// It is empty when there are none.
func RepoMap(workspaceRoot, goal string, ign *security.IgnoreRules, pol *security.Policy) string {
	syms, err := index.LoadOrBuild(workspaceRoot, goal, ign, pol)
	if err != nil || len(syms) == 0 {
		return ""
	}
	return repoMapHeader + index.FormatSymbols(syms, 0)
}

// BuildTurn assembles the 12-section layout into provider messages.
func BuildTurn(in TurnInput) TurnOutput {
	if in.Estimator == nil {
		in.Estimator = NewEstimator()
	}
	if in.Phase == "" {
		in.Phase = tools.PhaseEditing
	}
	variant := in.PromptVariant
	if variant == "" {
		variant = VariantCompact
	}
	rendered, err := RenderVariant(variant, in.ToolSpecs, in.Parallel)
	if err != nil {
		rendered = RenderedPrompt{SystemRules: "You are muxon.", ToolCatalog: "Tools available."}
	}

	instructions, _ := LoadProjectInstructions(in.WorkspaceRoot, in.Trusted)
	budget := TurnInputBudget(in.ContextWindow)
	pb := PrefixBudget{TurnInputBudget: budget}
	instructions, repoText, note := pb.Apply(instructions, in.RepoMap)

	sec3 := skillCatalog(in.Skills, budget)
	sec4 := designNote(in.DesignFile) + mockupNote(in.Mockup, in.Skills) + instructions
	if note != "" {
		sec4 = note + sec4
	}
	sec5 := repoText

	prefixHash := hashPrefixSections(rendered.SystemRules, rendered.ToolCatalog, sec3, sec4, sec5)

	system := strings.Join([]string{
		rendered.SystemRules,
		rendered.ToolCatalog,
		sec3,
		sec4,
		sec5,
	}, "\n\n")

	history := in.History
	if !in.DisableCompaction {
		history = CompactHistory(in.History, HistoryBudget(in.ContextWindow, in.LoadedSkills, in.Estimator), in.ContextWindow, in.Estimator)
	}

	phaseLine := "Active: " + activeToolsForPhase(in.Phase, in.ToolSpecs) + "\n"
	if in.MaxToolRounds > 0 {
		phaseLine += fmt.Sprintf("Tool rounds: %d/%d\n", in.ToolRounds, in.MaxToolRounds)
		if in.ToolRounds >= wrapUpAt(in.MaxToolRounds) {
			phaseLine += wrapUpNudge + "\n"
		}
	}
	var step2 string
	if in.ToolProtocol == "two_step" {
		step2 = "Step-2: emit flat JSON tool call for one tool.\n"
		if rendered.Example != "" {
			step2 += rendered.Example + "\n"
		}
	}

	msgs := []provider.Message{{Role: "system", Content: system}}
	msgs = append(msgs, skillMessages(in.LoadedSkills)...)
	msgs = append(msgs, history...)
	tail := phaseLine + step2
	if tail != "" {
		msgs = append(msgs, provider.Message{Role: "user", Content: tail})
	}
	if in.Goal != "" && !historyEndsWithGoal(history, in.Goal) {
		msgs = append(msgs, provider.Message{Role: "user", Content: in.Goal})
	}

	out := TurnOutput{
		Messages:             msgs,
		PrefixHash:           prefixHash,
		EstimatedInputTokens: in.Estimator.EstimateMessages(msgs),
	}
	if in.ToolProtocol == "native" {
		for _, s := range in.ToolSpecs {
			out.Tools = append(out.Tools, provider.ToolDef{
				Name:        s.Name,
				Description: s.Description,
				Parameters:  s.Parameters,
			})
		}
	}
	return out
}

// TurnInputBudget is the prompt budget for a model window: the window minus a
// 10% margin and reserved output tokens, and at least half of a tiny window.
func TurnInputBudget(contextWindow int) int {
	if contextWindow <= 0 {
		contextWindow = 32768
	}
	margin := int(float64(contextWindow) * 0.1)
	return max(contextWindow-margin-4096, contextWindow/2)
}

func hashPrefixSections(s1, s2, s3, s4, s5 string) string {
	h := sha256.Sum256([]byte(strings.Join([]string{s1, s2, s3, s4, s5}, "\x1e")))
	return hex.EncodeToString(h[:16])
}

func historyEndsWithGoal(history []provider.Message, goal string) bool {
	if len(history) == 0 {
		return false
	}
	last := history[len(history)-1]
	return last.Role == "user" && last.Content == goal
}

func activeToolsForPhase(phase string, specs []tools.Spec) string {
	if phase == "" {
		phase = tools.PhaseEditing
	}
	names := make([]string, 0, len(specs))
	for _, s := range specs {
		if tools.CheckPhase(phase, s.Name) == nil {
			names = append(names, s.Name)
		}
	}
	return strings.Join(names, ", ")
}

// wrapUpAt is the completed-round count where the model is told to finish.
// That is the earlier of 80% of max and the last five rounds.
func wrapUpAt(max int) int {
	if max <= 0 {
		return 0
	}
	atPct := max * 80 / 100
	last := max - 5
	if last < 0 {
		last = 0
	}
	if last < atPct {
		return last
	}
	return atPct
}

// PrefixHashForSession returns hash for unchanged prefix fields (tests).
func PrefixHashForSession(in TurnInput) string {
	out := BuildTurn(in)
	return out.PrefixHash
}
