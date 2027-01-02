package director

import (
	"context"
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

const (
	verifyCommandQuestion = "No verify command was found for this workspace. Type the command that checks the change, or choose one."
	skipVerifyChoice      = "Finish without verifying"

	// proposeVerifyCommand asks the model for a command, because it can read what
	// the project says about itself and muxon's detection knows only a few files.
	proposeVerifyCommand = "muxon does not know which command checks this project. Look for it in AGENTS.md, the README, the CI config and the build files, then call finish again with verify_command set to it. The user approves it before it runs. Don't guess: if the project has no such command, call finish without verify_command."

	// NoVerifyCommandDetail tells the user what an unverified headless run lacks.
	NoVerifyCommandDetail = "the change was not checked: no verify command is known; set one with --verify-cmd or [verify] command in muxon.toml"

	// ReasonPreexistingFailures ends a goal whose check still fails, because the model says
	// that the failures are older than its change. muxon did not check that.
	ReasonPreexistingFailures = "preexisting_failures"

	// ReasonOnlyMockups ends a goal that changed nothing but mock-ups, which the check of
	// the project does not cover.
	ReasonOnlyMockups = "only_mockups"

	// ReasonNothingToCheck ends a goal that changed files in a chat without a project, where
	// no command checks them.
	ReasonNothingToCheck = "nothing_to_check"

	// PreexistingFailuresDetail tells the user what such a run did not prove.
	PreexistingFailuresDetail = "the check still fails; the model says that these failures are older than its change, and muxon did not check that"

	olderFailures = "\n\nmuxon did not run this check before your change, so it doesn't know if a failure is older. Fix what your change broke and what the goal asks for. If only failures are left that have nothing to do with either, leave them alone and call finish with preexisting_failures set to true. The check then runs again and has to show the same failures."

	// exitNotVerified tells a script that the check did not pass on the change.
	exitNotVerified = 3
)

// newFailuresText answers a claim of preexisting failures when the check does not show the
// failures that the model knew when it made the claim.
func newFailuresText(added []string) string {
	if len(added) == 0 {
		return "\n\nmuxon can't tell whether these are the failures of the last check, so it did not accept preexisting_failures."
	}
	return "\n\nThe last check did not have these lines, so muxon did not accept preexisting_failures:\n" + strings.Join(added, "\n")
}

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
