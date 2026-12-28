package director

import (
	"context"
	"fmt"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/verifier"
)

const (
	verifyCommandQuestion = "No verify command was found for this workspace. Type the command that checks the change, or choose 1."
	skipVerifyChoice      = "Finish without verifying"
)

// askVerifyCommand asks the user for a verify command until one can run.
// It returns an empty command when the user chooses to finish without verifying.
func askVerifyCommand(ctx context.Context, ask func(context.Context, string, []string) (string, error)) (string, error) {
	question := verifyCommandQuestion
	for {
		answer, err := ask(ctx, question, []string{skipVerifyChoice})
		if err != nil {
			return "", fmt.Errorf("ask for verify command: %w", err)
		}
		answer = strings.TrimSpace(answer)
		if answer == skipVerifyChoice {
			return "", nil
		}
		argv := strings.Fields(answer)
		if verifier.CommandExists(argv) {
			return answer, nil
		}
		question = verifyCommandQuestion
		if len(argv) > 0 {
			question = fmt.Sprintf("%q was not found on PATH. %s", argv[0], verifyCommandQuestion)
		}
	}
}
