package tui

import (
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// contextText says how full the context of the model is, with a line for each part.
func contextText(u app.Usage) string {
	if u.ContextWindow <= 0 {
		return app.ContextUnknown
	}
	lines := []string{"context " + u.ContextSummary() + " · " + u.Model}
	for _, part := range u.ContextParts() {
		if part.Tokens > 0 {
			share := float64(part.Tokens) / float64(u.ContextWindow)
			lines = append(lines, fmt.Sprintf("  %s%8s  %s", padRight(part.Name, 24), app.FormatTokens(part.Tokens), app.FormatShare(share)))
		}
	}
	return strings.Join(append(lines, app.ContextEstimated), "\n")
}
