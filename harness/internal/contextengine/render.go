package contextengine

import (
	"fmt"
	"io/fs"
	"runtime"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/assets"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const (
	VariantCompact  = "compact"
	VariantStandard = "standard"
)

// runRules asks the model to check its own work. It names no language or
// framework: how to run a project comes from the project.
const runRules = `
Before you finish a change, run what you changed and read the output. A passing build does not show that a program works.
Find out how to run it from the project instructions, README, or build files. Do not guess.
Start a server with process, never with shell, which waits for the program to exit. Then request what you changed with shell and read the log with process.
Fix what fails and run it again. In your summary, say what you ran and what you could not check.`

// RenderedPrompt is the stable prefix text for sections 1–2 (and compact example in section 2 tail).
type RenderedPrompt struct {
	SystemRules string
	ToolCatalog string
	Example     string
}

// RenderVariant loads embedded templates and builds the tool catalog.
func RenderVariant(variant string, specs []tools.Spec, parallel bool) (RenderedPrompt, error) {
	if variant == "" {
		variant = VariantCompact
	}
	rulesPath := fmt.Sprintf("prompts/%s/rules.tmpl", variant)
	rules, err := fs.ReadFile(assets.PromptFS, rulesPath)
	if err != nil {
		return RenderedPrompt{}, err
	}
	out := RenderedPrompt{
		SystemRules: strings.TrimSpace(string(rules)),
		ToolCatalog: renderCatalog(specs, variant, parallel),
	}
	if offersCommands(specs) {
		out.SystemRules += runRules + "\nCommands run on " + runtime.GOOS + "."
	}
	if variant == VariantCompact {
		ex, err := fs.ReadFile(assets.PromptFS, "prompts/compact/example_two_step.tmpl")
		if err != nil {
			return RenderedPrompt{}, err
		}
		out.Example = strings.TrimSpace(string(ex))
	}
	return out, nil
}

func offersCommands(specs []tools.Spec) bool {
	var shell, process bool
	for _, s := range specs {
		shell = shell || s.Name == "shell"
		process = process || s.Name == "process"
	}
	return shell && process
}

func renderCatalog(specs []tools.Spec, variant string, parallel bool) string {
	var b strings.Builder
	b.WriteString("Tool catalog:\n")
	for _, s := range specs {
		line := s.Name + ": " + s.Description
		if variant == VariantStandard {
			line += " — use only when needed for the goal"
		}
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if parallel {
		b.WriteString("Protocol: you may call up to 8 independent tools in one turn (for example several reads or searches). Call dependent tools in later turns.\n")
	} else {
		b.WriteString("Protocol: call one tool per turn with valid JSON arguments.\n")
	}
	return b.String()
}

// SystemBlock returns sections 1–2 combined for golden hashing.
func SystemBlock(r RenderedPrompt) string {
	var b strings.Builder
	b.WriteString(r.SystemRules)
	b.WriteByte('\n')
	b.WriteString(r.ToolCatalog)
	if r.Example != "" {
		b.WriteByte('\n')
		b.WriteString(r.Example)
	}
	return b.String()
}
