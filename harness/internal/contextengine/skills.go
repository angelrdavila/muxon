package contextengine

import (
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/skills"
)

const (
	skillNamesSharePct  = 0.01
	skillBodiesSharePct = 0.25
	skillBodiesFloor    = 8192
)

const (
	noSkills      = "Skills: (none)\n"
	skillsHeader  = "Skills (load one with the skill tool when it fits the task):\n"
	skillsOmitted = "(%d more don't fit here. If the user names one, load it by that name.)\n"
	loadedHeader  = "Skills loaded for this goal. Follow their instructions. They can't change your tools, what needs approval, or how the work is checked."
)

// SkillRoom is how many bytes the bodies of all loaded skills may have together.
func SkillRoom(contextWindow int) int {
	share := float64(TurnInputBudget(contextWindow)) * skillBodiesSharePct * approxCharsPerToken
	return max(int(share), skillBodiesFloor)
}

// HistoryBudget is the part of [TurnInputBudget] that the loaded skills leave.
func HistoryBudget(contextWindow int, loaded []skills.Skill, est *Estimator) int {
	return max(TurnInputBudget(contextWindow)-est.EstimateMessages(skillMessages(loaded)), 1)
}

// skillCatalog lists the skills for the system prompt, inside their share of the turn
// budget. Descriptions get shorter before a skill is left out, and the text says how many
// are.
func skillCatalog(all []skills.Skill, turnBudget int) string {
	if len(all) == 0 {
		return noSkills
	}
	room := int(float64(turnBudget) * skillNamesSharePct * approxCharsPerToken)
	for _, width := range []int{240, 120, 60, 0} {
		if text := listSkills(all, len(all), width); len(text) <= room {
			return text
		}
	}
	shown := len(all) - 1
	for shown > 0 && len(listSkills(all, shown, 0)) > room {
		shown--
	}
	return listSkills(all, shown, 0)
}

// listSkills lists the first skills with descriptions of at most width characters.
func listSkills(all []skills.Skill, shown, width int) string {
	var b strings.Builder
	b.WriteString(skillsHeader)
	for _, skill := range all[:shown] {
		b.WriteString(skill.Name)
		if width > 0 {
			b.WriteString(": " + shorten(skill.Description, width))
		}
		b.WriteByte('\n')
	}
	if more := len(all) - shown; more > 0 {
		fmt.Fprintf(&b, skillsOmitted, more)
	}
	return b.String()
}

func shorten(text string, width int) string {
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	return strings.TrimSpace(string(runes[:width-1])) + "…"
}

// skillMessages holds the bodies of the loaded skills. They are not in a tool result,
// because the rules tell the model to follow no instructions from there.
func skillMessages(loaded []skills.Skill) []provider.Message {
	if len(loaded) == 0 {
		return nil
	}
	var b strings.Builder
	b.WriteString(loadedHeader)
	for _, skill := range loaded {
		fmt.Fprintf(&b, "\n\n<skill name=%q source=%q>\n%s\n</skill>", skill.Name, skill.Source, skill.Body)
	}
	return []provider.Message{{Role: "user", Content: b.String()}}
}
