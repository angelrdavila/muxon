package testutil

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestShorterLog(t *testing.T) {
	root, err := filepath.Abs(string(filepath.Separator))
	if err != nil {
		t.Fatal(err)
	}
	temporary, other := filepath.Join(root, "zorp"), filepath.Join(root, "zorpish", "a.zz")
	lines := func(all ...string) string { return strings.Join(all, "\n") + "\n" }
	log := lines("# test log", "getenv ZORP", "stat "+other, "open "+filepath.Join(temporary, "a.zz"), "stat "+temporary,
		"open a.zz", "getenv ZORP", "stat "+other, "open "+other, "chdir "+temporary, "open a.zz")
	want := lines("# test log", "getenv ZORP", "stat "+other, "open a.zz", "open "+other, "chdir "+temporary, "open a.zz")
	if got := string(shorterLog([]byte(log), []string{temporary})); got != want {
		t.Errorf("shorterLog() = %s, want %s", got, want)
	}
}
