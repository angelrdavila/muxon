package contextengine

// PrefixBudget caps slow-changing prefix sections for small windows.
type PrefixBudget struct {
	// TurnInputBudget is in tokens.
	TurnInputBudget int
}

const (
	agentsSharePct   = 0.05
	repoMapSharePct  = 0.08
	prefixMaxShare   = 0.25
	agentsFloorBytes = 1024
	agentsCeilBytes  = 4096
	repoFloorBytes   = 1024
	repoCeilBytes    = 16384
)

// Apply trims AGENTS.md and returns how many bytes it leaves for the repo map, which gives way
// first. The note tells the model where the rest of AGENTS.md is.
func (b PrefixBudget) Apply(agents string) (trimmed string, repoMapBytes int, note string) {
	if b.TurnInputBudget <= 0 {
		b.TurnInputBudget = 32768
	}
	room := float64(b.TurnInputBudget) * approxCharsPerToken
	agentsMax := clampInt(int(room*agentsSharePct), agentsFloorBytes, agentsCeilBytes)
	repoMax := clampInt(int(room*repoMapSharePct), repoFloorBytes, repoCeilBytes)
	prefixMax := int(room * prefixMaxShare)

	trimmed = truncateBytes(agents, min(agentsMax, prefixMax))
	if trimmed != agents {
		note = "Full AGENTS.md available via read.\n"
	}
	return trimmed, max(min(repoMax, prefixMax-len(trimmed)), 0), note
}

func truncateBytes(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	return s[:max] + "\n...[trimmed]"
}

func clampInt(v, floor, ceil int) int {
	if v < floor {
		return floor
	}
	if v > ceil {
		return ceil
	}
	return v
}
