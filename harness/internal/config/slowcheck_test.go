package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSlowChecks(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	slow := func(project, command string, limit time.Duration) bool {
		return IsSlowCheck(func() string { return project }, command, limit)
	}
	set := func(project, command string, on bool) {
		t.Helper()
		if err := SetSlowCheck(project, command, time.Minute, on); err != nil {
			t.Fatal(err)
		}
	}
	set("p", "zorp", true)
	set("p", "blip", true)
	if !slow("p", "zorp", time.Minute) || !slow("p", "blip", time.Second) {
		t.Error("a slow check was forgotten")
	}
	if slow("q", "zorp", time.Minute) || slow("p", "other", time.Minute) || slow("p", "zorp", time.Hour) {
		t.Error("another project, command or longer limit counts as slow")
	}
	set("p", "zorp", false)
	if slow("p", "zorp", time.Minute) || !slow("p", "blip", time.Minute) {
		t.Error("only the check that was fast should be forgotten")
	}

	path := filepath.Join(home, "slow-checks.json")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(string(b), time.Now().Format("2006"), "2001", 1)
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil { //nolint:gosec // G703: the file of the test in its temp folder
		t.Fatal(err)
	}
	if slow("p", "blip", time.Minute) {
		t.Error("an old entry still counts")
	}
}
