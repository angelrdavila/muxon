package director

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// TestZorpRunner is a test runner that no list mentions. It notes its arguments in
// the file that the first one names, hangs on
// "slow" and fails on "bad".
func TestZorpRunner(t *testing.T) {
	t.Parallel()
	if flag.NArg() == 0 {
		t.Skip("only runs as a subprocess")
	}
	args := flag.Args()[1:]
	f, err := os.OpenFile(flag.Arg(0), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = fmt.Fprintln(f, strings.Join(args, " "))
	_ = f.Close()
	if slices.Contains(args, "slow") {
		time.Sleep(time.Minute)
	}
	if slices.Contains(args, "bad") {
		t.Fatal("zorp failed")
	}
}

// zorp is a project that the made-up runner checks.
type zorp struct {
	t        *testing.T
	dir, log string
}

func newZorp(t *testing.T, settings map[string]string) zorp {
	t.Helper()
	z := zorp{t: t, dir: t.TempDir(), log: filepath.Join(t.TempDir(), "log")}
	var toml strings.Builder
	toml.WriteString("[verify]\ntimeout = \"4s\"\n")
	for key, args := range settings {
		fmt.Fprintf(&toml, "%s = '%s'\n", key, z.command(args))
	}
	z.write("muxon.toml", toml.String())
	return z
}

func (z zorp) command(args string) string {
	return `"` + os.Args[0] + `" "-test.run=^TestZorpRunner$" "` + z.log + `" ` + args
}

func (z zorp) write(name, content string) {
	z.t.Helper()
	if err := os.WriteFile(filepath.Join(z.dir, name), []byte(content), 0o600); err != nil {
		z.t.Fatal(err)
	}
}

func (z zorp) commit() {
	z.t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=z", "-c", "user.email=z@example.com", "commit", "-q", "-m", "z"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = z.dir
		if out, err := cmd.CombinedOutput(); err != nil {
			z.t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

// runs returns what the runner was called with since the last call.
func (z zorp) runs() []string {
	b, _ := os.ReadFile(z.log)
	_ = os.Remove(z.log)
	return strings.Split(strings.TrimSpace(strings.ReplaceAll(string(b), "\r\n", "\n")), "\n")
}

func (z zorp) goal(script []provider.Response, edit func(*Config)) Outcome {
	z.t.Helper()
	cfg := sessionConfig(z.t, z.dir, scripted.New(script))
	cfg.Interactive, cfg.DisableEscalation = false, true
	if edit != nil {
		edit(&cfg)
	}
	out, err := Run(context.Background(), cfg)
	if err != nil {
		z.t.Fatal(err)
	}
	return out
}

func finishWith(t *testing.T, args map[string]any) provider.Response {
	t.Helper()
	args["summary"] = "s"
	b, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return finishCall("f", string(b))
}

func wantEnd(t *testing.T, out Outcome, reason string, exit int, caveat string) {
	t.Helper()
	if out.State != StateDone || out.Reason != reason || out.ExitCode != exit || !strings.Contains(out.Caveat(), caveat) {
		t.Errorf("ended as %s %s %d (%s), want done %s %d (%s)", out.State, out.Reason, out.ExitCode, out.Caveat(), reason, exit, caveat)
	}
}

func sent(out Outcome) string {
	var b strings.Builder
	for _, m := range out.History {
		b.WriteString(m.Content + "\n")
	}
	return b.String()
}

func TestAffectedCommand(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name, affected string
		noRepository   bool
		delete         bool
		override       string
		want           string
		wantReason     string
	}{
		{name: "changed files", affected: "only {files}", want: "only a.zz b c.zz", wantReason: ReasonAffectedPassed},
		{name: "no placeholder", affected: "only", want: "only", wantReason: ReasonAffectedPassed},
		{name: "files without git", affected: "only {files}", noRepository: true, want: "only a.zz b c.zz", wantReason: ReasonAffectedPassed},
		{name: "base without git", affected: "only {base}", noRepository: true, want: "full", wantReason: "verified"},
		{name: "deleted file", affected: "only {files}", delete: true, want: "full", wantReason: "verified"},
		{name: "explicit command wins", affected: "only", override: "mine", want: "mine", wantReason: "verified"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			z := newZorp(t, map[string]string{"command": "full", "affected_command": tt.affected})
			z.write("old.zz", "old\n")
			if !tt.noRepository {
				z.commit()
			}
			script := []provider.Response{writeCall(t, "1", "a.zz", "a\n"), writeCall(t, "2", "b c.zz", "b\n")}
			if tt.delete {
				script = append(script, provider.Response{ToolCalls: []provider.ToolCall{{ID: "3", Name: "delete", Arguments: json.RawMessage(`{"path":"old.zz"}`)}}, FinishReason: "tool_calls"})
			}
			out := z.goal(append(script, finishWith(t, map[string]any{})), func(cfg *Config) {
				if tt.override != "" {
					cfg.VerifyCmd = z.command(tt.override)
				}
			})
			wantEnd(t, out, tt.wantReason, 0, "")
			if (out.Caveat() != "") != (tt.wantReason == ReasonAffectedPassed) {
				t.Errorf("caveat = %q", out.Caveat())
			}
			if got := z.runs(); !slices.Equal(got, []string{tt.want}) {
				t.Errorf("runs = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestAffectedCommandComparesWithTheStartOfTheGoal(t *testing.T) {
	t.Parallel()
	z := newZorp(t, map[string]string{"command": "full", "affected_command": "since={base}"})
	z.commit()
	head, err := exec.Command("git", "-C", z.dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	out := z.goal([]provider.Response{writeCall(t, "1", "a.zz", "a\n"), finishWith(t, map[string]any{})}, nil)
	wantEnd(t, out, ReasonAffectedPassed, 0, "not the full check")
	if got := z.runs(); !slices.Equal(got, []string{"since=" + strings.TrimSpace(string(head))}) {
		t.Errorf("runs = %q, want the commit %s", got, head)
	}
}

func TestFailedAffectedTestsGoBackToTheModel(t *testing.T) {
	t.Parallel()
	z := newZorp(t, map[string]string{"command": "full", "affected_command": "bad"})
	out := z.goal([]provider.Response{
		writeCall(t, "1", "a.zz", "a\n"), finishWith(t, map[string]any{}), finishWith(t, map[string]any{"preexisting_failures": true}),
	}, nil)
	wantEnd(t, out, ReasonPreexistingFailures, 3, "")
	if got := z.runs(); !slices.Equal(got, []string{"bad", "bad"}) {
		t.Errorf("runs = %q", got)
	}
}

func TestModelProposesTheAffectedCommand(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name             string
		approve          bool
		want, wantReason string
	}{
		{name: "approved", approve: true, want: "only", wantReason: ReasonAffectedPassed},
		{name: "declined", want: "full", wantReason: "verified"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			z := newZorp(t, map[string]string{"command": "full"})
			proposal := z.command("only")
			answer, wantCommand := normalCheckChoice, ""
			if tt.approve {
				answer, wantCommand = proposal, proposal
			}
			asked := 0
			ask := func(cfg *Config) {
				cfg.Interactive = true
				cfg.AskUser = func(_ context.Context, _ string, choices []string) (string, error) {
					asked++
					if !slices.Equal(choices, []string{proposal, normalCheckChoice}) {
						t.Errorf("choices = %q", choices)
					}
					return answer, nil
				}
			}
			script := []provider.Response{writeCall(t, "1", "a.zz", "a\n"), finishWith(t, map[string]any{"affected_command": proposal})}
			out := z.goal(script, ask)
			wantEnd(t, out, tt.wantReason, 0, "")
			if out.AffectedCommand != wantCommand || out.AffectedDeclined == tt.approve {
				t.Errorf("outcome carries %q %t", out.AffectedCommand, out.AffectedDeclined)
			}
			z.goal(script, func(cfg *Config) {
				ask(cfg)
				cfg.AffectedCommand, cfg.AffectedDeclined = out.AffectedCommand, out.AffectedDeclined
			})
			if got := z.runs(); asked != 1 || !slices.Equal(got, []string{tt.want, tt.want}) {
				t.Errorf("asked %d times, runs = %q, want one question and %q twice", asked, got, tt.want)
			}
		})
	}
	t.Run("headless", func(t *testing.T) {
		t.Parallel()
		z := newZorp(t, map[string]string{"command": "full"})
		out := z.goal([]provider.Response{writeCall(t, "1", "a.zz", "a\n"), finishWith(t, map[string]any{"affected_command": z.command("only")})}, nil)
		wantEnd(t, out, "verified", 0, "")
		if got := z.runs(); !slices.Equal(got, []string{"full"}) {
			t.Errorf("runs = %q: a command that only the model proposed ran", got)
		}
	})
}

func TestModelPicksTestsWhenTheCheckIsTooSlow(t *testing.T) {
	t.Parallel()
	z := newZorp(t, map[string]string{"command": "slow", "filter_command": "one {filter}"})
	change := writeCall(t, "1", "zorp_test.zz", "check Blip\n")
	picks := finishWith(t, map[string]any{"tests": []string{"Blip", "Other"}, "tests_reason": "They use a.zz."})
	out := z.goal([]provider.Response{change, finishWith(t, map[string]any{}), picks}, nil)
	wantEnd(t, out, ReasonPickedPassed, 3, "Blip, Other (They use a.zz)")
	if got := z.runs(); !slices.Equal(got, []string{"slow", "one Blip", "one Other"}) {
		t.Errorf("runs = %q", got)
	}

	out = z.goal([]provider.Response{change, finishWith(t, map[string]any{}), picks}, nil)
	wantEnd(t, out, ReasonPickedPassed, 3, "")
	if got := z.runs(); !slices.Equal(got, []string{"one Blip", "one Other"}) {
		t.Errorf("runs of the next goal = %q, want no wait for the slow check", got)
	}
	if text := sent(out); !strings.Contains(text, "is too slow") || !strings.Contains(text, "one {filter}") {
		t.Errorf("the model was not asked to pick tests:\n%s", text)
	}
}

func TestPickedTestsAreChecked(t *testing.T) {
	t.Parallel()
	change := writeCall(t, "1", "zorp_test.zz", "check Blip\n")
	pick := func(tests ...string) provider.Response { return finishWith(t, map[string]any{"tests": tests}) }
	none := pick()
	for _, tt := range []struct {
		name     string
		script   []provider.Response
		want     []string
		reason   string
		exit     int
		wantText string
	}{
		{
			name: "changed test left out", script: []provider.Response{change, none, pick("Other"), pick("Other", "zorp_test.zz")}, want: []string{"slow", "one Other", "one zorp_test.zz"},
			reason: ReasonPickedPassed, exit: 3, wantText: "leave out test files that you changed: zorp_test.zz",
		},
		{
			name: "flag", script: []provider.Response{change, none, pick("--Blip"), pick("Blip")}, want: []string{"slow", "one Blip"},
			reason: ReasonPickedPassed, exit: 3, wantText: "must not start with a dash",
		},
		{name: "no test", script: []provider.Response{change, none, none}, want: []string{"slow"}, reason: "unverified", exit: 3},
		{name: "wrong every time", script: []provider.Response{change, none, pick("Other"), pick("Other"), pick("Other")}, want: []string{"slow"}, reason: "unverified", exit: 3},
		{
			name: "one fails", script: []provider.Response{change, none, pick("Blip", "bad"), finishWith(t, map[string]any{"preexisting_failures": true})}, want: []string{"slow", "one Blip", "one bad", "one Blip", "one bad"},
			reason: ReasonPreexistingFailures, exit: 3, wantText: "the tests that you picked",
		},
		{name: "hang that the model fixes", script: []provider.Response{change, none, writeCall(t, "2", "a.zz", "a\n"), none, none}, want: []string{"slow", "slow"}, reason: "unverified", exit: 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			z := newZorp(t, map[string]string{"command": "slow", "filter_command": "one {filter}"})
			out := z.goal(tt.script, nil)
			wantEnd(t, out, tt.reason, tt.exit, "")
			if got := z.runs(); !slices.Equal(got, tt.want) {
				t.Errorf("runs = %q, want %q", got, tt.want)
			}
			if !strings.Contains(sent(out), tt.wantText) {
				t.Errorf("the model was not told %q:\n%s", tt.wantText, sent(out))
			}
		})
	}
}

func TestPickedCommandNeedsApproval(t *testing.T) {
	t.Parallel()
	change := writeCall(t, "1", "a.zz", "a\n")
	script := func(z zorp) []provider.Response {
		pick := finishWith(t, map[string]any{"tests_command": z.command("mine")})
		return []provider.Response{change, finishWith(t, map[string]any{}), pick, finishWith(t, map[string]any{})}
	}
	for _, tt := range []struct {
		name     string
		decision tools.Decision
		reason   string
		want     []string
	}{
		{"allowed", tools.AllowOnce, ReasonPickedPassed, []string{"slow", "mine"}},
		{"denied", tools.Deny, "unverified", []string{"slow"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			z := newZorp(t, map[string]string{"command": "slow"})
			asked := 0
			out := z.goal(script(z), func(cfg *Config) {
				cfg.Interactive, cfg.Permission = true, "edit"
				cfg.AskCommand = func(context.Context, tools.CommandRequest) (tools.Answer, error) {
					asked++
					return tools.Answer{Decision: tt.decision}, nil
				}
			})
			wantEnd(t, out, tt.reason, 3, "")
			if got := z.runs(); asked != 1 || !slices.Equal(got, tt.want) {
				t.Errorf("asked %d times, runs = %q, want %q", asked, got, tt.want)
			}
		})
	}
	t.Run("headless", func(t *testing.T) {
		t.Parallel()
		z := newZorp(t, map[string]string{"command": "slow"})
		out := z.goal(script(z), nil)
		wantEnd(t, out, "unverified", 3, "filter_command")
		if got := z.runs(); !slices.Equal(got, []string{"slow"}) {
			t.Errorf("runs = %q", got)
		}
	})
}
