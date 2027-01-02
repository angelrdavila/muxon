package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func TestUsageOfAGoal(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	model, err := manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	model.Free, model.InputPerM, model.OutputPerM, model.Capabilities.ContextWindow = false, 10, 100, 50_000
	replies := scripted.FixtureFix()
	for i := range replies {
		replies[i].Usage = provider.Usage{InputTokens: 1000 * (i + 1), OutputTokens: 10}
	}
	s := testSession(t)
	events := watch(t, s)
	s.SetConnection(Connection{Provider: scripted.New(replies), Manifest: manifest})
	if err := s.Send("fix the failing test"); err != nil {
		t.Fatal(err)
	}
	var (
		usage   Usage
		started []CheckStarted
		checks  []CheckFinished
	)
	for _, ev := range until(t, events, isKind[GoalFinished]) {
		switch ev := ev.(type) {
		case EngineEvent:
			usage.Add(ev.Event)
		case CheckStarted:
			if len(checks) > 0 {
				t.Error("the check started after it finished")
			}
			started = append(started, ev)
		case CheckFinished:
			checks = append(checks, ev)
		}
	}
	want := Usage{InputTokens: 6000, OutputTokens: 30, CostUSD: usage.CostUSD, Model: model.Model, ContextTokens: 3010, ContextWindow: 50_000}
	parts := usage.ContextParts()
	sum := 0
	for _, part := range parts {
		sum += part.Tokens
	}
	if sum != 3010 || parts[len(parts)-1].Tokens != 10 || parts[0].Tokens <= 0 || parts[1].Tokens <= 0 {
		t.Errorf("the context has %+v, want parts that add up to 3010", parts)
	}
	want.ContextSent, want.ContextReply = usage.ContextSent, 10
	if usage != want || usage.Cost() != "$0.06" {
		t.Errorf("usage = %+v, cost %s\nwant    %+v, cost $0.06", usage, usage.Cost(), want)
	}
	if len(started) != 1 || len(checks) != 1 || !slices.Equal(started[0].Command, checks[0].Command) {
		t.Fatalf("started %+v, finished %+v, want one check", started, checks)
	}
	if !checks[0].Passed || !strings.Contains(checks[0].Excerpt, "ok") {
		t.Errorf("checks = %+v, want one that passed, with its output", checks)
	}
}

func TestUsageCost(t *testing.T) {
	t.Parallel()
	const success = string(provider.CallOutcomeSuccess)
	priced := observability.Event{Type: "model.call", Outcome: success, InputTokens: 5, CostUSD: 1.5, CostKnown: true}
	unpriced := observability.Event{Type: "model.call", Outcome: success, InputTokens: 5}
	for _, tt := range []struct {
		name   string
		events []observability.Event
		want   string
	}{
		{"nothing yet", nil, "$0.00"},
		{"free", []observability.Event{{Type: "model.call", Outcome: success, CostKnown: true}}, "$0.00"},
		{"priced", []observability.Event{priced, priced}, "$3.00"},
		{"very little", []observability.Event{{Type: "model.call", CostUSD: 0.0004, CostKnown: true}}, "under $0.01"},
		{"no price", []observability.Event{unpriced}, "cost unknown"},
		{"no usage reported", []observability.Event{{Type: "model.call", Outcome: success}}, "cost unknown"},
		{"one of each", []observability.Event{priced, unpriced}, "$1.50 and unknown"},
		{"refused before it cost anything", []observability.Event{{Type: "model.call", Outcome: "failure"}}, "$0.00"},
		{"other events", []observability.Event{{Type: "zorp", CostUSD: 7, CostKnown: true}}, "$0.00"},
	} {
		var usage Usage
		for _, ev := range tt.events {
			usage.Add(ev)
		}
		if got := usage.Cost(); got != tt.want {
			t.Errorf("%s: %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestFormatTokens(t *testing.T) {
	t.Parallel()
	for n, want := range map[int]string{0: "0", 999: "999", 1000: "1.0k", 12_345: "12.3k", 999_949: "999.9k", 999_950: "1.0M", 2_500_000: "2.5M"} {
		if got := FormatTokens(n); got != want {
			t.Errorf("FormatTokens(%d) = %s, want %s", n, got, want)
		}
	}
}
