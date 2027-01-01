package director

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// longGoal has more text than the first line that a folded message keeps.
var longGoal = "Can the sum be improved?\n" + strings.Repeat("Mind the zorp. ", 30) + "\nKeep its name."

// goalsIn returns where msgs have text, and how many messages are marked as the goal.
func goalsIn(msgs []provider.Message, text string) (at []int, marked int) {
	for i, msg := range msgs {
		if strings.Contains(msg.Content, text) {
			at = append(at, i)
		}
		if msg.Goal {
			marked++
		}
	}
	return at, marked
}

// isStep2 reports whether req asks for the arguments of a tool that the model just named.
func isStep2(req provider.Request) bool {
	return strings.HasPrefix(req.Messages[len(req.Messages)-1].Content, "Fill arguments for tool")
}

func TestGoalIsSentOnce(t *testing.T) {
	for _, protocol := range []string{"native", "two_step", "fenced"} {
		t.Run(protocol, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			patch := func(id, search, replace string) []provider.Response {
				return useTool(t, protocol, id, "patch", map[string]any{
					"path": "sum.go", "format": "search_replace", "replacements": []map[string]string{{"search": search, "replace": replace}},
				})
			}
			finish := func(id string) []provider.Response {
				return useTool(t, protocol, id, "finish", map[string]any{"summary": "done"})
			}
			var calls []provider.Response
			for _, call := range [][]provider.Response{
				useTool(t, protocol, "1", "read", map[string]any{"path": "sum.go", "start_line": 1, "end_line": 9}),
				patch("2", "return a - b", "return 0"), finish("3"), patch("4", "return 0", "return a + b"), finish("5"),
			} {
				calls = append(calls, call...)
			}
			got := skillRun{protocol: protocol, calls: calls, edit: func(cfg *Config) {
				cfg.Goal, cfg.EditFormat, cfg.DisableEscalation = longGoal, "search_replace", true
			}}.run(t)
			if got.err != nil || got.out.Reason != "verified" {
				t.Fatalf("outcome = %+v, %v", got.out, got.err)
			}
			failures := 0
			for i, req := range got.requests {
				at, marked := goalsIn(req.Messages, longGoal)
				if len(at) != 1 || marked != 1 || at[0] != 1 {
					t.Errorf("request %d has the goal at %v, %d marked, want it once after the system prompt", i, at, marked)
				}
				if isStep2(req) {
					continue
				}
				n := len(req.Messages)
				if !strings.HasPrefix(req.Messages[n-1].Content, "Active: ") {
					t.Errorf("request %d ends with %q, want the phase line", i, req.Messages[n-1].Content)
				}
				if strings.HasPrefix(req.Messages[n-2].Content, "verify failed") {
					failures++
				}
			}
			if failures != 1 {
				t.Errorf("%d requests have the failed check as the newest news, want the one after it", failures)
			}
		})
	}
}

func TestSameGoalTwice(t *testing.T) {
	const again = "Go on with the zorp."
	t.Setenv("MUXON_HOME", t.TempDir())
	run := func(history []provider.Message, answer string) skillResult {
		t.Helper()
		calls := append(useTool(t, "native", "1", "list", map[string]any{"path": "."}), provider.Response{Text: answer})
		got := skillRun{protocol: "native", calls: calls, edit: func(cfg *Config) { cfg.Goal, cfg.History = again, history }}.run(t)
		if got.err != nil || got.out.State != StateDone {
			t.Fatalf("outcome = %+v, %v", got.out, got.err)
		}
		return got
	}
	first := run(nil, "First answer.")
	second := run(first.out.History, "Second answer.")
	for i, req := range second.requests {
		at, marked := goalsIn(req.Messages, again)
		answer, _ := goalsIn(req.Messages, "First answer.")
		if len(at) != 2 || marked != 1 || len(answer) != 1 || !req.Messages[at[1]].Goal || at[1] != answer[0]+1 {
			t.Errorf("request %d has the goals at %v, %d marked, and the first answer at %v", i, at, marked, answer)
		}
	}
}

// The note about a missing picture changes the text of the goal.
func TestGoalWithAPictureIsSentOnce(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	calls := append(useTool(t, "native", "1", "list", map[string]any{"path": "."}), provider.Response{Text: "Done."})
	got := skillRun{protocol: "native", calls: calls, edit: func(cfg *Config) {
		cfg.Goal, cfg.Pictures = longGoal, []provider.Image{{Path: "gone.png", MediaType: "image/png", Width: 9, Height: 9}}
	}}.run(t)
	if got.err != nil || len(got.requests) != 2 {
		t.Fatalf("%d requests, %+v, %v", len(got.requests), got.out, got.err)
	}
	for i, req := range got.requests {
		at, marked := goalsIn(req.Messages, longGoal)
		if len(at) != 1 || marked != 1 || !strings.Contains(req.Messages[at[0]].Content, "[No picture here") {
			t.Errorf("request %d has the goal at %v, %d marked", i, at, marked)
		}
	}
}

func TestGoalStaysWholeInALongChat(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	const files = 6
	var calls []provider.Response
	for i := range files {
		calls = append(calls, useTool(t, "native", fmt.Sprint(i), "read", map[string]any{"path": fmt.Sprintf("zorp%d.txt", i), "start_line": 1, "end_line": 60})...)
	}
	calls = append(calls, provider.Response{Text: "Read them all."})
	got := skillRun{protocol: "native", window: 8192, calls: calls, edit: func(cfg *Config) {
		cfg.Goal = longGoal
		cfg.History = []provider.Message{{Role: "user", Content: "What is a zorp?"}, {Role: "assistant", Content: "A thing.\n" + strings.Repeat("It has many sides. ", 2000)}}
		for i := range files {
			text := strings.Repeat(fmt.Sprintf("zorp %d is here\n", i), 60)
			if err := os.WriteFile(filepath.Join(cfg.Workspace, fmt.Sprintf("zorp%d.txt", i)), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}}.run(t)
	if got.err != nil || got.out.State != StateDone {
		t.Fatalf("outcome = %+v, %v", got.out, got.err)
	}
	for i, req := range got.requests {
		if at, marked := goalsIn(req.Messages, longGoal); len(at) != 1 || marked != 1 {
			t.Errorf("request %d has the goal at %v, %d marked", i, at, marked)
		}
	}
	last := got.requests[len(got.requests)-1].Messages
	before, _ := goalsIn(last, "Earlier in this session:")
	goal, _ := goalsIn(last, longGoal)
	after, _ := goalsIn(last, "Done so far for this request:")
	if len(before) != 1 || len(after) != 1 || before[0] > goal[0] || after[0] < goal[0] {
		t.Errorf("the chat before the goal is at %v, the goal at %v and its work at %v:\n%s", before, goal, after, got.last(t))
	}
}
