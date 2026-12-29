package tools

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func TestApproveCommand(t *testing.T) {
	tests := []struct {
		name    string
		env     Env
		answer  CommandAnswer
		ok      bool
		asked   bool
		errText string
	}{
		{name: "once", answer: CommandAnswer{Decision: AllowOnce}, ok: true, asked: true},
		{name: "session", answer: CommandAnswer{Decision: AllowSession}, ok: true, asked: true},
		{name: "deny", answer: CommandAnswer{Decision: Deny}, asked: true, errText: "did not allow"},
		{name: "deny with a comment", answer: CommandAnswer{Comment: "use pnpm"}, asked: true, errText: "use pnpm"},
		{name: "unknown decision denies", answer: CommandAnswer{Decision: 99}, asked: true, errText: "did not allow"},
		{name: "all without auto mode denies", answer: CommandAnswer{Decision: AllowAll}, asked: true, errText: "did not allow"},
		{name: "auto", env: Env{AutoApprove: true}, ok: true},
		{name: "auto asks after web content", env: Env{AutoApprove: true, Session: &SessionState{Tainted: true}}, asked: true, errText: "did not allow"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got *CommandRequest
			env := tt.env
			env.AskCommand = func(_ context.Context, req CommandRequest) (CommandAnswer, error) {
				got = &req
				return tt.answer, nil
			}
			argv := []string{"npm", "install"}
			err := env.ApproveCommand(context.Background(), "web", argv)
			if (err == nil) != tt.ok || (got != nil) != tt.asked {
				t.Fatalf("ApproveCommand() = %v (asked %t), want ok %t asked %t", err, got != nil, tt.ok, tt.asked)
			}
			if err != nil && !strings.Contains(err.Error(), tt.errText) {
				t.Errorf("error %q does not contain %q", err, tt.errText)
			}
			if got == nil {
				return
			}
			tainted := tt.env.Session != nil && tt.env.Session.Tainted
			if !slices.Equal(got.Argv, argv) || got.Dir != "web" || got.WebContent != tainted || got.MayAllowAll {
				t.Errorf("request = %+v, want argv %q in web, web content %t", *got, argv, tainted)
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
		AskCommand: func(context.Context, CommandRequest) (CommandAnswer, error) {
			asked++
			return CommandAnswer{Decision: AllowSession}, nil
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

func TestAllowAllTurnsOnAutoMode(t *testing.T) {
	var got *CommandRequest
	decision := AllowAll
	env := Env{
		Session:   &SessionState{},
		Approvals: NewCommandApprovals(true),
		AskCommand: func(_ context.Context, req CommandRequest) (CommandAnswer, error) {
			got = &req
			return CommandAnswer{Decision: decision}, nil
		},
	}
	approve := func(argv ...string) error {
		got = nil
		return env.ApproveCommand(context.Background(), ".", argv)
	}
	if err := approve("made-up-tool", "build"); err != nil || got == nil || !got.MayAllowAll {
		t.Fatalf("first command: err %v, request %+v", err, got)
	}
	if err := approve("another-tool"); err != nil || got != nil {
		t.Fatalf("auto mode: err %v, asked %t", err, got != nil)
	}
	env.Session.Tainted = true
	if err := approve("another-tool"); err == nil || got == nil || got.MayAllowAll {
		t.Fatalf("after web content: err %v, request %+v", err, got)
	}
	env.Session.Tainted = false
	env.Approvals.SetAuto(false)
	decision = Deny
	if err := approve("another-tool"); err == nil || got == nil {
		t.Fatalf("auto mode off: err %v, asked %t", err, got != nil)
	}
}

func TestAutoModeRespectsCap(t *testing.T) {
	env := Env{
		Approvals: NewCommandApprovals(false),
		AskCommand: func(_ context.Context, req CommandRequest) (CommandAnswer, error) {
			if req.MayAllowAll {
				t.Error("auto mode offered above the cap")
			}
			return CommandAnswer{Decision: AllowAll}, nil
		},
	}
	if err := env.ApproveCommand(context.Background(), ".", []string{"go", "version"}); err == nil {
		t.Error("ApproveCommand() accepted a decision that was not offered")
	}
	if env.Approvals.SetAuto(true) || env.Approvals.Auto() {
		t.Error("auto mode turned on above the cap")
	}
}

func TestFormatCommandShowsHiddenCharacters(t *testing.T) {
	got := FormatCommand([]string{"npm", "run", "a b", "x\nRun this", "\x1b[2K", "p\u0430y"})
	want := `npm run "a b" "x\nRun this" "\x1b[2K" "p\u0430y"`
	if got != want {
		t.Errorf("FormatCommand() = %s, want %s", got, want)
	}
}
