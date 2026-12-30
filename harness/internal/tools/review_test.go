package tools_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
	"github.com/PLACEHOLDER/muxon/harness/internal/workspace"
)

const zorpPage = ".muxon/mockups/zorp/index.html"

func reviewEnv(t *testing.T) (*tools.Env, func(string)) {
	t.Helper()
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &tools.Env{Workspace: ws, Session: &tools.SessionState{}}, func(path string) {
		t.Helper()
		if err := ws.WriteFile(filepath.FromSlash(path), []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestReviewOfAMockup(t *testing.T) {
	const change, look, bad, failed, end = "change", "look", "bad look", "failed look", "end"
	for _, tt := range []struct {
		name  string
		steps []string
		// want is a part of each answer to end. An empty one lets the goal end.
		want []string
	}{
		{"never looked", []string{change, end, end}, []string{"did not look", ""}},
		{"looked and changed nothing", []string{change, look, end, end}, []string{"three worst faults", ""}},
		{"looked, changed and looked again", []string{change, look, change, look, end}, []string{""}},
		{"changed after the last look", []string{change, look, change, end, look, end}, []string{"did not look", ""}},
		{"problems are left", []string{change, look, change, bad, end, end}, []string{"layout problems", ""}},
		{"problems after the last look", []string{change, bad, change, bad, change, bad, end}, []string{""}},
		{"changed after the last look of all", []string{change, bad, change, bad, change, bad, change, end, end}, []string{"did not look", ""}},
		{"no browser", []string{change, failed, end}, []string{""}},
		{"no browser, and a change after that", []string{change, failed, change, end}, []string{""}},
		{"no change", []string{look, end}, []string{""}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env, write := reviewEnv(t)
			var got []string
			for _, step := range tt.steps {
				switch step {
				case change:
					write(zorpPage)
				case end:
					got = append(got, env.MissingReview())
				default:
					env.NoteLook(zorpPage, map[string]tools.Look{look: {}, bad: {Flaws: 2}, failed: {Failed: true}}[step])
				}
			}
			for i, want := range tt.want {
				if (got[i] == "") != (want == "") || !strings.Contains(got[i], want) {
					t.Errorf("end %d: %q, want %q", i+1, got[i], want)
				}
			}
		})
	}
}

func TestReviewIsPerMockup(t *testing.T) {
	env, write := reviewEnv(t)
	write("src/main.zz")
	if got := env.MissingReview(); got != "" {
		t.Errorf("a file of the project needs a review: %q", got)
	}
	write(zorpPage)
	write(".muxon/mockups/other/style.css")
	if n := env.NoteLook("src/zorp.html", tools.Look{}); n != 0 {
		t.Errorf("a page of the project counts as look %d", n)
	}
	env.NoteLook(zorpPage, tools.Look{})
	if got := env.MissingReview(); !strings.Contains(got, ".muxon/mockups/other") {
		t.Errorf("missing = %q, want the other mock-up first", got)
	}
	if got := env.MissingReview(); !strings.Contains(got, ".muxon/mockups/zorp once") {
		t.Errorf("missing = %q, want the review of zorp", got)
	}
}
