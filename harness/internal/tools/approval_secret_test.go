package tools

import (
	"context"
	"testing"
)

// TestSecretsNeedTheirOwnApproval checks who decides about a command that gets a secret, in
// every mode.
func TestSecretsNeedTheirOwnApproval(t *testing.T) {
	t.Parallel()
	auto := func() *Approvals {
		a := NewApprovals(true)
		a.SetAuto(true)
		return a
	}
	allowed := func(secrets ...string) func() *Approvals {
		return func() *Approvals {
			a := auto()
			env := Env{Session: &SessionState{}, Approvals: a, AskCommand: func(context.Context, CommandRequest) (Answer, error) {
				return Answer{Decision: AllowSession}, nil
			}}
			if err := env.ApproveCommand(t.Context(), ".", []string{"zorp", "push"}, secrets...); err != nil {
				t.Fatal(err)
			}
			return a
		}
	}
	for name, tt := range map[string]struct {
		approvals func() *Approvals
		full      bool
		tainted   bool
		asked     bool
	}{
		"asking":                               {approvals: func() *Approvals { return NewApprovals(true) }, asked: true},
		"auto mode":                            {approvals: auto, asked: true},
		"full tier":                            {approvals: func() *Approvals { return nil }, full: true, asked: true},
		"allowed for the session":              {approvals: allowed("TOKEN")},
		"allowed without a secret":             {approvals: allowed(), asked: true},
		"allowed with another secret":          {approvals: allowed("OTHER"), asked: true},
		"allowed with more secrets":            {approvals: allowed("OTHER", "TOKEN"), asked: true},
		"allowed for the session, web content": {approvals: allowed("TOKEN"), tainted: true, asked: true},
		"auto mode, web content":               {approvals: auto, tainted: true, asked: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var got *CommandRequest
			env := Env{Session: &SessionState{Tainted: tt.tainted}, Approvals: tt.approvals(), AutoApprove: tt.full}
			env.AskCommand = func(_ context.Context, req CommandRequest) (Answer, error) {
				got = &req
				return Answer{Decision: AllowAll}, nil
			}
			err := env.ApproveCommand(t.Context(), ".", []string{"zorp", "push"}, "TOKEN")
			if (got != nil) != tt.asked || (err != nil) != tt.asked {
				t.Fatalf("asked %t, error %v, want asked %t, and no approval by an answer that turns auto mode on", got != nil, err, tt.asked)
			}
			if got != nil && (len(got.Secrets) != 1 || got.Secrets[0] != "TOKEN" || got.MayAllowAll || got.WebContent != tt.tainted) {
				t.Errorf("request = %+v", *got)
			}
			env.AskCommand = nil
			if err := env.ApproveCommand(t.Context(), ".", []string{"zorp", "pull"}, "TOKEN"); err == nil {
				t.Error("a command got a secret without a user")
			}
		})
	}
}
