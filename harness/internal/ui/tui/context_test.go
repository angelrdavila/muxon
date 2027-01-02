package tui

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
)

func TestContextText(t *testing.T) {
	t.Parallel()
	var usage app.Usage
	if got := contextText(usage); got != app.ContextUnknown {
		t.Errorf("before the first call: %q", got)
	}
	usage.Add(observability.Event{
		Type: "model.call", ModelID: "zorp", InputTokens: 200, OutputTokens: 50, ContextWindow: 1000,
		ContextParts: observability.ContextParts{Conversation: 1, ToolUse: 3},
	})
	got := contextText(usage)
	for _, want := range []string{"250 of 1.0k tokens (25%) · zorp", "Tool calls and results", "150  15%", "Latest reply", app.ContextEstimated} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
	if strings.Contains(got, "Pictures") {
		t.Errorf("a part without tokens is listed:\n%s", got)
	}
}

func TestContextOfAResumedSession(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	m := NewModel(savedSession(t, t.TempDir(), manifest))
	if got := contextText(m.usage); !strings.HasPrefix(got, "context ") {
		t.Errorf("after the resume: %q", got)
	}
	if m.usage.InputTokens != 0 || m.usage.Unpriced != 0 {
		t.Errorf("the earlier call is counted again: %+v", m.usage)
	}
}
