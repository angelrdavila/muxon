package tools

import (
	"context"
	"strings"
	"testing"
)

func TestApproveCommand(t *testing.T) {
	install := []string{"npm", "install"}
	tests := []struct {
		name    string
		env     Env
		answer  string
		ok      bool
		asked   bool
		errText string
	}{
		{name: "once", answer: AllowOnce, ok: true, asked: true},
		{name: "yes", answer: "Yes", ok: true, asked: true},
		{name: "deny", answer: DenyCommand, asked: true, errText: "did not allow"},
		{name: "empty answer", asked: true, errText: "did not allow"},
		{name: "other text denies", answer: "use pnpm", asked: true, errText: "use pnpm"},
		{name: "auto", env: Env{AutoApprove: true}, ok: true},
		{name: "auto asks after web content", env: Env{AutoApprove: true, Session: &SessionState{Tainted: true}}, answer: DenyCommand, asked: true, errText: "did not allow"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := false
			env := tt.env
			env.AskUser = func(_ context.Context, question string, _ []string) (string, error) {
				asked = true
				if !strings.Contains(question, "npm install") {
					t.Errorf("question %q does not show the command", question)
				}
				return tt.answer, nil
			}
			err := env.ApproveCommand(context.Background(), ".", install)
			if (err == nil) != tt.ok || asked != tt.asked {
				t.Fatalf("ApproveCommand() = %v (asked %t), want ok %t asked %t", err, asked, tt.ok, tt.asked)
			}
			if err != nil && !strings.Contains(err.Error(), tt.errText) {
				t.Errorf("error %q does not contain %q", err, tt.errText)
			}
		})
	}
}

func TestApproveCommandWithoutUser(t *testing.T) {
	for _, env := range []Env{{}, {AutoApprove: true, Session: &SessionState{Tainted: true}}} {
		if err := env.ApproveCommand(context.Background(), ".", []string{"npm", "install"}); err == nil {
			t.Error("ApproveCommand() = nil without a user")
		}
	}
}

func TestSessionApprovalMatchesExactCommand(t *testing.T) {
	asked := 0
	env := Env{
		Session:   &SessionState{},
		Approvals: &CommandApprovals{},
		AskUser: func(context.Context, string, []string) (string, error) {
			asked++
			return AllowSession, nil
		},
	}
	steps := []struct {
		dir     string
		argv    []string
		tainted bool
		asked   int
	}{
		{".", []string{"npm", "install"}, false, 1},
		{".", []string{"npm", "install"}, false, 1},
		{".", []string{"npm", "install", "left-pad"}, false, 2},
		{"web", []string{"npm", "install"}, false, 3},
		{".", []string{"npm install"}, false, 4},
		{".", []string{"npm", "install"}, true, 5},
	}
	for i, step := range steps {
		env.Session.Tainted = step.tainted
		if err := env.ApproveCommand(context.Background(), step.dir, step.argv); err != nil {
			t.Fatal(err)
		}
		if asked != step.asked {
			t.Errorf("step %d: asked %d times, want %d", i, asked, step.asked)
		}
	}
}

func TestFormatCommandShowsHiddenCharacters(t *testing.T) {
	got := FormatCommand([]string{"npm", "run", "a b", "x\nRun this", "\x1b[2K", "p\u0430y"})
	want := `npm run "a b" "x\nRun this" "\x1b[2K" "p\u0430y"`
	if got != want {
		t.Errorf("FormatCommand() = %s, want %s", got, want)
	}
}
