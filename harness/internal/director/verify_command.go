package director

import (
	"context"
	"fmt"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/verifier"
)

const (
	verifyCommandQuestion = "No verify command was found for this workspace. Type the command that checks the change, or choose one."
	skipVerifyChoice      = "Finish without verifying"

	// proposeVerifyCommand asks the model for a command, because it can read what
	// the project says about itself and muxon's detection knows only a few files.
	proposeVerifyCommand = "muxon does not know which command checks this project. Look for it in AGENTS.md, the README, the CI config and the build files, then call finish again with verify_command set to it. The user approves it before it runs. Don't guess: if the project has no such command, call finish without verify_command."

	// NoVerifyCommandDetail tells the user what an unverified headless run lacks.
	NoVerifyCommandDetail = "the change was not checked: no verify command is known; set one with --verify-cmd or [verify] command in muxon.toml"

	// exitNotVerified tells a script that nothing checked the change.
	exitNotVerified = 3
)

// askVerifyCommand asks the user for a verify command until one can run.
// The first choice is the model's proposal, if it can run. It returns an empty
// command when the user chooses to finish without verifying.
func askVerifyCommand(ctx context.Context, ask func(context.Context, string, []string) (string, error), proposal string) (string, error) {
	question := verifyCommandQuestion
	choices := []string{skipVerifyChoice}
	if proposal = strings.TrimSpace(proposal); verifier.CommandExists(verifier.SplitCommand(proposal)) {
		choices = []string{proposal, skipVerifyChoice}
	}
	for {
		answer, err := ask(ctx, question, choices)
		if err != nil {
			return "", fmt.Errorf("ask for verify command: %w", err)
		}
		answer = strings.TrimSpace(answer)
		if answer == skipVerifyChoice {
			return "", nil
		}
		argv := verifier.SplitCommand(answer)
		if verifier.CommandExists(argv) {
			return answer, nil
		}
		question = verifyCommandQuestion
		if len(argv) > 0 {
			question = fmt.Sprintf("%q was not found on PATH. %s", argv[0], verifyCommandQuestion)
		}
	}
}
