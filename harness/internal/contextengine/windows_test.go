package contextengine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/index"
)

func bigRepoMap(t *testing.T) *index.Map {
	t.Helper()
	dir := t.TempDir()
	for i := range 400 {
		folder := filepath.Join(dir, fmt.Sprintf("part%d", i%8))
		if err := os.MkdirAll(folder, 0o750); err != nil {
			t.Fatal(err)
		}
		content := fmt.Sprintf("proc firstStep%d(a) {\n}\nproc nextStep%d(a) {\n}\n", i, i)
		if err := os.WriteFile(filepath.Join(folder, fmt.Sprintf("file%d.zorp", i)), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return RepoMap(dir, "", nil, nil)
}

func TestLongInstructionsLeaveTheRepoMapItsShare(t *testing.T) {
	t.Parallel()
	for window, want := range map[int]int{8192: 1146, 32768: 7111, 65536: 15368, 200_000: repoCeilBytes} {
		agents, repoMap, note := PrefixBudget{TurnInputBudget: TurnInputBudget(window)}.Apply(strings.Repeat("A", 5000))
		if len(agents) < agentsFloorBytes || note == "" {
			t.Errorf("window %d: AGENTS.md has %d bytes and the note %q, want its share and a note", window, len(agents), note)
		}
		if repoMap < want-1 || repoMap > want+1 {
			t.Errorf("window %d: the repo map gets %d bytes, want its share of %d", window, repoMap, want)
		}
	}
}

func TestSmallWindowTrimsRepoMapFirst(t *testing.T) {
	t.Parallel()
	agents, repoMap, note := PrefixBudget{TurnInputBudget: 1500}.Apply(strings.Repeat("A", 1000))
	if len(agents) != 1000 || note != "" {
		t.Errorf("AGENTS.md has %d bytes and the note %q, want all of it", len(agents), note)
	}
	if repoMap <= 0 || repoMap >= repoFloorBytes {
		t.Errorf("the repo map gets %d bytes, want what AGENTS.md leaves", repoMap)
	}
}

func TestPrefixBudgetInTinyWindows(t *testing.T) {
	t.Parallel()
	for budget := 1; budget < 200_000; budget = budget*3/2 + 1 {
		for _, size := range []int{0, 900, 2000, 5000} {
			agents, repoMap, _ := PrefixBudget{TurnInputBudget: budget}.Apply(strings.Repeat("A", size))
			if repoMap < 0 || repoMap > repoCeilBytes || repoMap > 0 && len(agents)+repoMap > int(float64(budget)*approxCharsPerToken*prefixMaxShare) {
				t.Errorf("budget %d, AGENTS.md of %d bytes: %d bytes stay and the map gets %d", budget, size, len(agents), repoMap)
			}
		}
	}
}

func TestRepoMapFitsTheWindow(t *testing.T) {
	t.Parallel()
	m := bigRepoMap(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "AGENTS.md"), []byte(strings.Repeat("Be kind.\n", 400)), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, window := range []int{2048, 8192, 16384, 32768, 200_000} {
		in := TurnInput{Goal: "go", RepoMap: m, WorkspaceRoot: root, Trusted: true, ContextWindow: window}
		out := BuildTurn(in)
		instructions, _ := LoadProjectInstructions(root, true)
		_, most, _ := PrefixBudget{TurnInputBudget: TurnInputBudget(window)}.Apply(instructions)
		_, text, found := strings.Cut(out.Messages[0].Content, repoMapHeader)
		if size := len(repoMapHeader) + len(text); found && size > most {
			t.Errorf("window %d: the map has %d bytes, want at most %d", window, size, most)
		}
		if window >= 16384 && (!found || !strings.HasSuffix(text, "list or search.\n")) {
			t.Errorf("window %d: no whole map: %q", window, text)
		}
		if again := BuildTurn(in); again.PrefixHash != out.PrefixHash {
			t.Errorf("window %d: the prefix changed between two turns", window)
		}
	}
	if text := renderRepoMap(nil, 5000); text != "" {
		t.Errorf("map of an unreadable workspace = %q", text)
	}
}
