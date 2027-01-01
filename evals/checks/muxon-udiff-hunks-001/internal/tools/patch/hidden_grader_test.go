package patch_test

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/tools/patch"
)

func TestHiddenUDiff(t *testing.T) {
	const letters = "a\nb\nc\nd\ne\nf\ng\n"
	tests := []struct {
		name, content, diff, want, strategy string
	}{
		{
			name: "earlier hunks shift later ones", content: letters, strategy: "exact",
			diff: "@@ -1,2 +1,4 @@\n a\n+x\n+y\n b\n@@ -3,2 +5,1 @@\n c\n-d\n@@ -6,2 +7,3 @@\n f\n+z\n g\n",
			want: "a\nx\ny\nb\nc\ne\nf\nz\ng\n",
		},
		{
			name: "repeated lines use the shifted position", content: "k\nv\nk\nv\nk\nv\n", strategy: "exact",
			diff: "@@ -1,1 +1,3 @@\n+0\n+0\n k\n@@ -3,2 +5,2 @@\n k\n-v\n+w\n",
			want: "0\n0\nk\nv\nk\nw\nk\nv\n",
		},
		{
			name: "empty context line without its space", content: "a\n\nb\n", strategy: "exact",
			diff: "@@ -1,3 +1,3 @@\n a\n\n-b\n+B\n\n",
			want: "a\n\nB\n",
		},
		{
			name: "wrong counts", content: letters, strategy: "exact",
			diff: "@@ -2,9 +2,1 @@\n b\n-c\n+C\n",
			want: "a\nb\nC\nd\ne\nf\ng\n",
		},
		{
			name: "no counts", content: letters, strategy: "exact",
			diff: "@@ -3 +3 @@\n-c\n+C\n",
			want: "a\nb\nC\nd\ne\nf\ng\n",
		},
		{
			name: "zero count adds after the line", content: letters, strategy: "exact",
			diff: "@@ -2,0 +3,1 @@\n+x\n@@ -7,0 +9,1 @@\n+end\n",
			want: "a\nb\nx\nc\nd\ne\nf\ng\nend\n",
		},
		{
			name: "zero start adds at the top", content: letters, strategy: "exact",
			diff: "@@ -0,0 +1,2 @@\n+x\n+y\n",
			want: "x\ny\n" + letters,
		},
		{
			name: "removed line that starts with dashes", content: "-- old\nselect 1\n", strategy: "exact",
			diff: "--- a.sql\n+++ b.sql\n@@ -1,2 +1,2 @@\n--- old\n+-- new\n select 1\n",
			want: "-- new\nselect 1\n",
		},
		{
			name: "no newline marker", content: "a\nb", strategy: "exact",
			diff: "@@ -1,2 +1,2 @@\n a\n-b\n\\ No newline at end of file\n+c\n\\ No newline at end of file\n",
			want: "a\nc",
		},
		{
			name: "wrong line number, one match", content: letters, strategy: "fuzzy",
			diff: "@@ -1,2 +1,2 @@\n e\n-f\n+F\n",
			want: "a\nb\nc\nd\ne\nF\ng\n",
		},
		{
			name: "line number past the end", content: letters, strategy: "fuzzy",
			diff: "@@ -90,1 +90,1 @@\n-c\n+C\n",
			want: "a\nb\nC\nd\ne\nf\ng\n",
		},
		{
			name: "moved hunk only looks after the previous one", content: "k\nv\nx\nk\nv\n", strategy: "fuzzy",
			diff: "@@ -1,2 +1,2 @@\n k\n-v\n+w\n@@ -3,2 +3,2 @@\n k\n-v\n+z\n",
			want: "k\nw\nx\nk\nz\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, strategy, err := patch.ApplyUDiff(tt.content, tt.diff)
			if err != nil {
				t.Fatal(err)
			}
			if string(out) != tt.want {
				t.Errorf("got  %q\nwant %q", out, tt.want)
			}
			if strategy != tt.strategy {
				t.Errorf("strategy = %q, want %q", strategy, tt.strategy)
			}
		})
	}
}

func TestHiddenUDiffRejects(t *testing.T) {
	tests := []struct{ name, content, diff, want string }{
		{"second hunk doesn't match", "a\nb\nc\n", "@@ -1,1 +1,1 @@\n-a\n+A\n@@ -3,1 +3,1 @@\n-z\n+Z\n", "hunk 2"},
		{"ambiguous move", "x\nk\ny\nk\n", "@@ -1,1 +1,1 @@\n-k\n+K\n", "hunk 1"},
		{"nothing to match past the end", "a\n", "@@ -9,0 +10,1 @@\n+b\n", "hunk 1"},
		{"no hunk", "a\n", "just text\n", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, _, err := patch.ApplyUDiff(tt.content, tt.diff)
			if err == nil {
				t.Fatalf("applied: %q", out)
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %q, want it to name %q", err, tt.want)
			}
		})
	}
}
