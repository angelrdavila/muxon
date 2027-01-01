package main

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/ui/devmenu"
)

func TestMenuNeedsTerminal(t *testing.T) {
	for _, args := range [][]string{{}, {"evals"}} {
		isolate(t)
		_, err := execute(args...)
		if err == nil || !strings.Contains(err.Error(), "needs a terminal") {
			t.Errorf("muxdev %v error = %v, want a terminal error", args, err)
		}
	}
}

func TestUnknownCommandsFail(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{{"nope"}, {"evals", "nope"}} {
		if _, err := execute(args...); err == nil || !strings.Contains(err.Error(), "unknown command") {
			t.Errorf("muxdev %v error = %v, want unknown command", args, err)
		}
	}
}

func TestRepeatCommandParses(t *testing.T) {
	t.Parallel()
	line := repeatCommand(devmenu.Selection{
		Provider: "anthropic", Model: "claude-haiku-5-5", TaskIDs: []string{"a", "b"}, Trials: 2, BudgetUSD: 0.5,
	})
	want := "muxdev evals run --provider anthropic --model claude-haiku-5-5 --trials 2 --budget-usd 0.5 --task a --task b"
	if line != want {
		t.Fatalf("repeatCommand = %q, want %q", line, want)
	}
	if err := newEvalsRunCmd().ParseFlags(strings.Fields(line)[3:]); err != nil {
		t.Fatal(err)
	}
}

func TestRepeatCommandForChecksParses(t *testing.T) {
	t.Parallel()
	line := repeatCommand(devmenu.Selection{Checks: true, Provider: "deepinfra", Model: "qwen3-9b", TaskIDs: []string{"edit/a"}, Trials: 3, BudgetUSD: 1})
	if want := "muxdev evals check --provider deepinfra --model qwen3-9b --trials 3 --budget-usd 1 --check edit/a"; line != want {
		t.Fatalf("repeatCommand = %q, want %q", line, want)
	}
	if err := newEvalsCheckCmd().ParseFlags(strings.Fields(line)[3:]); err != nil {
		t.Fatal(err)
	}
}
