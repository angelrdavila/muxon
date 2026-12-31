package config

import (
	"os"
	"strings"
	"testing"
)

func TestSetAlwaysWorktree(t *testing.T) {
	for name, test := range map[string]struct {
		before string
		on     bool
		// after is empty when the file must stay as it is, with an error.
		after string
	}{
		"no file":              {"", true, "[worktree]\nalways = true\n"},
		"another table":        {"# mine\n[zorp]\nx = 1 # one", true, "# mine\n[zorp]\nx = 1 # one\n\n[worktree]\nalways = true\n"},
		"its table":            {"[worktree] # here\nsetup = \"make\"\n\n[zorp]\nalways = false\n", true, "[worktree] # here\nalways = true\nsetup = \"make\"\n\n[zorp]\nalways = false\n"},
		"its line":             {"[ worktree ]\n  always=true # yes\nsetup = \"make\"\n", false, "[ worktree ]\n  always=false # yes\nsetup = \"make\"\n"},
		"the same value":       {"[worktree]\nalways = true\n", true, "[worktree]\nalways = true\n"},
		"Windows lines":        {"[worktree]\r\nsetup = \"make\"\r\n", true, "[worktree]\r\nalways = true\r\nsetup = \"make\"\r\n"},
		"the last line":        {"[worktree]", true, "[worktree]\nalways = true"},
		"a similar key":        {"[worktree]\nalways_zorp = true\n", true, "[worktree]\nalways = true\nalways_zorp = true\n"},
		"a dotted key":         {"worktree.setup = \"make\"\n", true, ""},
		"an inline table":      {"worktree = { always = false }\n", true, ""},
		"text like it":         {"[zorp]\nx = \"\"\"\n[worktree]\n\"\"\"\n", true, ""},
		"another type":         {"[worktree]\nalways = \"no\"\n", true, ""},
		"a file with an error": {"[worktree\n", true, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			path, err := UserConfigPath()
			if err != nil {
				t.Fatal(err)
			}
			if test.before != "" {
				if err := os.WriteFile(path, []byte(test.before), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			err = SetAlwaysWorktree(test.on)
			after, readErr := os.ReadFile(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if test.after == "" {
				if err == nil || !strings.Contains(err.Error(), path) || string(after) != test.before {
					t.Errorf("SetAlwaysWorktree() = %v, and the file has %q", err, after)
				}
				return
			}
			if err != nil || string(after) != test.after {
				t.Fatalf("SetAlwaysWorktree() = %v, and the file has %q, want %q", err, after, test.after)
			}
			if user, err := LoadUserConfig(); err != nil || user.Worktree.Always != test.on {
				t.Errorf("LoadUserConfig() = %+v, %v", user.Worktree, err)
			}
		})
	}
}
