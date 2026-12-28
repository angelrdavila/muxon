package patch

import "testing"

func TestUDiffTwoHunks(t *testing.T) {
	content := "a\nb\nc\nd\ne\nf\ng\n"
	diff := `--- a/file
+++ b/file
@@ -1,2 +1,2 @@
-a
+A
 b
@@ -6,2 +6,2 @@ func f
 f
-g
+G
`
	out, strategy, err := ApplyUDiff(content, diff)
	if err != nil {
		t.Fatal(err)
	}
	if strategy != "exact" {
		t.Errorf("strategy = %q, want exact", strategy)
	}
	if want := "A\nb\nc\nd\ne\nf\nG\n"; string(out) != want {
		t.Errorf("got %q, want %q", out, want)
	}
}
