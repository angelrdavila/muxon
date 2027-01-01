package director

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// TestLargerModelGetsTheConversationBack has a small model read a file with rules, so that
// they are soon taken out again, and other models go on.
func TestLargerModelGetsTheConversationBack(t *testing.T) {
	t.Parallel()
	const rule = "Zorps are never round."
	dir := testutil.CopyFixture(t, "go-failing-test")
	files := map[string]string{"rules.zz": strings.Repeat(strings.Repeat("Blips are small. ", 8)+"\n", 40) + rule}
	for _, name := range []string{"a.zz", "b.zz", "c.zz", "d.zz", "e.zz"} {
		files[name] = strings.Repeat(strings.Repeat(name+" is a long file. ", 6)+"\n", 40)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	goal := func(window int, before Outcome, answers ...provider.Response) skillResult {
		t.Helper()
		got := skillRun{protocol: "native", window: window, calls: answers, edit: func(cfg *Config) {
			cfg.Workspace, cfg.History, cfg.Shortened = dir, before.History, before.Shortened
		}}.run(t)
		if got.err != nil || got.out.State != StateDone {
			t.Fatalf("the goal ended as %s, %s, %v", got.out.State, got.out.Reason, got.err)
		}
		return got
	}
	var reads []provider.Response
	for _, name := range []string{"rules.zz", "a.zz", "b.zz", "c.zz", "d.zz", "e.zz"} {
		reads = append(reads, call(t, name, "read", map[string]any{"path": name, "start_line": 1, "end_line": 50}))
	}
	done := provider.Response{Text: "Done."}

	small := goal(16384, Outcome{}, append(reads, done)...)
	if !strings.Contains(historyText(small.requests[1].Messages), rule) || strings.Contains(small.last(t), rule) {
		t.Fatal("the small model did not lose the rule after reading it, so this test proves nothing")
	}
	again := goal(16384, small.out, done)
	if strings.Contains(again.last(t), rule) {
		t.Error("a model with the same window gets what does not fit into it")
	}
	large := goal(262144, again.out, done)
	if got := large.last(t); !strings.Contains(got, rule) || strings.Count(got, "zorp it") != 3 {
		t.Errorf("the larger model does not have the whole conversation:\n%s", got)
	}
	if strings.Contains(goal(16384, large.out, done).last(t), rule) {
		t.Error("the conversation is not shortened again for a small model")
	}
}
