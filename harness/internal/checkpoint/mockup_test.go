package checkpoint

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/mockup"
)

func TestSnapshotsHaveTheMockups(t *testing.T) {
	t.Parallel()
	for name, ignore := range map[string]string{"plain": "", "ignored by the project": ".muxon/\n*.css\n"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			git := func(args ...string) string {
				t.Helper()
				out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput()
				if err != nil {
					t.Fatalf("git %v: %v %s", args, err, out)
				}
				return string(out)
			}
			git("init", "-q")
			page, style := mockup.Dir+"/zorp/index.html", mockup.Dir+"/zorp/style.css"
			write(t, root, ".gitignore", ignore)
			write(t, root, page, "one\n")
			write(t, root, style, "p {}\n")
			must(t, mockup.KeepOutOfCommits(root))
			write(t, root, ".muxon/rules.zz", "own\n")

			s := New(root, "s")
			must(t, s.Start(t.Context()))
			s.BeforeCommand(t.Context())
			write(t, root, page, "two\n")
			must(t, os.Remove(filepath.Join(root, filepath.FromSlash(style))))
			write(t, root, mockup.Dir+"/new/index.html", "new\n")
			write(t, root, ".muxon/rules.zz", "changed\n")
			must(t, s.AfterCommand(t.Context(), []string{mockup.Dir + "/new/index.html"}, []string{page, style}, nil))

			wantChanges(t, s, strings.Join([]string{
				"added " + mockup.Dir + "/new/index.html +1 -0",
				"modified " + page + " +1 -1",
				"deleted " + style + " +0 -1",
			}, "\n"))
			listing, err := s.shadow.git(t.Context(), nil, "ls-tree", "-r", "--name-only", s.shadow.tree)
			must(t, err)
			if got, want := strings.Fields(string(listing)), []string{".gitignore", page, style}; !slices.Equal(got, want) {
				t.Errorf("snapshot = %q, want %q", got, want)
			}
			if out := git("status", "--porcelain", "-uall"); strings.Contains(out, "mockups") {
				t.Errorf("git shows the mock-ups:\n%s", out)
			}

			if _, unsaved := undo(t, s); len(unsaved) > 0 {
				t.Errorf("not undone: %q", unsaved)
			}
			for path, want := range map[string]string{page: "one\n", style: "p {}\n", ".muxon/rules.zz": "changed\n"} {
				if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(path))); err != nil || string(got) != want {
					t.Errorf("%s = %q, %v, want %q", path, got, err, want)
				}
			}
			if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(mockup.Dir), "new", "index.html")); !os.IsNotExist(err) {
				t.Errorf("the new mock-up is still there: %v", err)
			}
		})
	}
}

func TestSnapshotDoesNotFollowALinkInsteadOfTheMockups(t *testing.T) {
	t.Parallel()
	root, other := t.TempDir(), t.TempDir()
	write(t, other, "zorp/index.html", "x")
	write(t, root, ".muxon/rules.zz", "own\n")
	link(t, other, filepath.Join(root, filepath.FromSlash(mockup.Dir)))
	s := New(root, "s")
	s.BeforeCommand(t.Context())
	if s.shadow.off {
		t.Error("the snapshot failed")
	}
}
