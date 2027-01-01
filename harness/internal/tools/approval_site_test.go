package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/security"
)

func webAddress(t *testing.T, raw string) security.Address {
	t.Helper()
	address, err := security.ParseAddress(raw)
	if err != nil {
		t.Fatal(err)
	}
	return address
}

func TestApproveSiteAnswers(t *testing.T) {
	answers := []struct {
		name   string
		answer Answer
		// again is whether the same site is asked about a second time, and other
		// whether another one is.
		ok, again, other bool
		errText          string
	}{
		{"once", Answer{Decision: AllowOnce}, true, true, true, ""},
		{"session", Answer{Decision: AllowSession}, true, false, true, ""},
		{"deny", Answer{Decision: Deny}, false, true, true, "do not open it again"},
		{"comment", Answer{Comment: "read the local docs"}, false, true, true, "read the local docs"},
		{"unknown", Answer{Decision: 99}, false, true, true, "did not allow"},
		{"all", Answer{Decision: AllowAll}, true, false, false, ""},
	}
	for _, tainted := range []bool{false, true} {
		for _, mayAuto := range []bool{false, true} {
			for _, tt := range answers {
				t.Run(fmt.Sprintf("%s tainted=%t auto=%t", tt.name, tainted, mayAuto), func(t *testing.T) {
					if tt.answer.Decision == AllowAll && (tainted || !mayAuto) {
						tt.ok, tt.again, tt.other, tt.errText = false, true, true, "did not allow"
					}
					var asked []SiteRequest
					env := &Env{Session: &SessionState{Tainted: tainted}, Approvals: NewApprovals(mayAuto)}
					env.AskSite = func(_ context.Context, req SiteRequest) (Answer, error) {
						asked = append(asked, req)
						return tt.answer, nil
					}
					err := env.ApproveSite(context.Background(), webAddress(t, "http://zorp.example:81/a?b"))
					if (err == nil) != tt.ok || len(asked) != 1 {
						t.Fatalf("ApproveSite() = %v after %d questions, want ok %t after 1", err, len(asked), tt.ok)
					}
					if err != nil && !strings.Contains(err.Error(), tt.errText) {
						t.Errorf("error %q does not contain %q", err, tt.errText)
					}
					if req := asked[0]; req.Address.String() != "http://zorp.example:81/a?b" || req.WebContent != tainted || req.MayAllowAll != (mayAuto && !tainted) {
						t.Errorf("request = %+v", req)
					}
					for address, want := range map[string]bool{"http://zorp.example:81/other": tt.again, "http://zorp.example/a?b": tt.other} {
						asked = nil
						_ = env.ApproveSite(context.Background(), webAddress(t, address))
						if (len(asked) > 0) != want {
							t.Errorf("%s asked %t, want %t", address, len(asked) > 0, want)
						}
					}
				})
			}
		}
	}
}

func TestApproveSiteWithoutAsking(t *testing.T) {
	auto := NewApprovals(true)
	auto.SetAuto(true)
	for _, tt := range []struct {
		name string
		env  Env
		ok   bool
	}{
		{"no user", Env{}, false},
		{"headless yolo", Env{AutoApprove: true}, true},
		{"headless yolo after web content", Env{AutoApprove: true, Session: &SessionState{Tainted: true}}, false},
		{"auto mode", Env{Approvals: auto}, true},
		{"auto mode after web content", Env{Approvals: auto, Session: &SessionState{Tainted: true}}, false},
	} {
		if err := tt.env.ApproveSite(context.Background(), webAddress(t, "https://zorp.example")); (err == nil) != tt.ok {
			t.Errorf("%s: ApproveSite() = %v, want ok %t", tt.name, err, tt.ok)
		}
	}
}

func TestSiteApprovalOutlivesWebContent(t *testing.T) {
	asked := 0
	env := &Env{Session: &SessionState{}, Approvals: NewApprovals(true), AskSite: func(context.Context, SiteRequest) (Answer, error) {
		asked++
		return Answer{Decision: AllowSession}, nil
	}}
	for _, step := range []struct {
		address string
		tainted bool
		asked   int
	}{
		{"https://docs.example/a", false, 1},
		{"https://docs.example/b", true, 1},
		{"http://docs.example/b", true, 2},
		{"https://docs.example:8443/b", true, 3},
		{"https://sub.docs.example/b", true, 4},
		{"https://docs.example/c", false, 4},
	} {
		env.Session.Tainted = step.tainted
		if err := env.ApproveSite(context.Background(), webAddress(t, step.address)); err != nil {
			t.Fatal(err)
		}
		if asked != step.asked {
			t.Errorf("%s: asked %d times, want %d", step.address, asked, step.asked)
		}
	}
}

func TestSitesAndCommandsAreApprovedApart(t *testing.T) {
	env := &Env{
		Approvals: NewApprovals(false),
		AskSite:   func(context.Context, SiteRequest) (Answer, error) { return Answer{Decision: AllowSession}, nil },
	}
	if err := env.ApproveSite(context.Background(), webAddress(t, "https://zorp.example")); err != nil {
		t.Fatal(err)
	}
	if err := env.ApproveCommand(context.Background(), "", []string{"https://zorp.example"}); err == nil {
		t.Error("an approved site allowed a command")
	}
}

func TestApproveSiteKeepsTheReasonNobodyAnswered(t *testing.T) {
	env := &Env{AskSite: func(ctx context.Context, _ SiteRequest) (Answer, error) {
		return Answer{Decision: AllowOnce}, context.Canceled
	}}
	if err := env.ApproveSite(context.Background(), webAddress(t, "https://zorp.example")); !errors.Is(err, context.Canceled) {
		t.Errorf("ApproveSite() = %v, want context.Canceled", err)
	}
}

func TestApproveSiteWhileTheUserSwitchesAutoMode(t *testing.T) {
	approvals := NewApprovals(true)
	address := webAddress(t, "https://zorp.example")
	var wg sync.WaitGroup
	for i := range 8 {
		env := &Env{Approvals: approvals, AskSite: func(context.Context, SiteRequest) (Answer, error) {
			return Answer{Decision: []Decision{AllowOnce, AllowSession, AllowAll}[i%3]}, nil
		}}
		wg.Go(func() {
			for range 50 {
				if err := env.ApproveSite(context.Background(), address); err != nil {
					t.Error(err)
				}
			}
		})
		wg.Go(func() {
			for n := range 50 {
				approvals.SetAuto(n%2 == 0)
			}
		})
	}
	wg.Wait()
}
