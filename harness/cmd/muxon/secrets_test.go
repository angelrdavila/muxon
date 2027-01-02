package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/secret/secrettest"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// runSecrets runs muxon secrets with what is on its standard input.
func runSecrets(t *testing.T, in string, args ...string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	rootCmd.SetArgs(append([]string{"secrets"}, args...))
	rootCmd.SetIn(strings.NewReader(in))
	rootCmd.SetOut(&out)
	rootCmd.SetErr(&out)
	defer func() {
		rootCmd.SetArgs(nil)
		rootCmd.SetIn(nil)
		rootCmd.SetOut(nil)
		rootCmd.SetErr(nil)
		for _, c := range []*cobra.Command{secretsAddCmd, secretsEditCmd} {
			sites := c.Flags().Lookup("site")
			if err := sites.Value.(pflag.SliceValue).Replace(nil); err != nil {
				t.Error(err)
			}
			sites.Changed = false
			for _, name := range []string{"description", "commands"} {
				flag := c.Flags().Lookup(name)
				if err := flag.Value.Set(flag.DefValue); err != nil {
					t.Error(err)
				}
				flag.Changed = false
			}
		}
	}()
	err := rootCmd.Execute()
	return out.String(), err
}

func wantValue(t *testing.T, name, want string) {
	t.Helper()
	s, err := app.FindSecret(name)
	if err != nil {
		t.Fatal(err)
	}
	if value, err := secret.Open(s); err != nil || value.Reveal() != want {
		t.Errorf("%s does not have the value that was typed: %v", name, err)
	}
}

func TestSecretsCommands(t *testing.T) {
	const first, second = "cli-value-zq51", "cli-value-zq52"
	secrettest.Use(t)
	t.Setenv(subproc.YieldsEnv, "")
	for _, step := range []struct {
		in, args, want string
		fails          bool
	}{
		{"", "", "no secrets", false},
		{first + "\n", "add ZORP_TOKEN --description reads", "saved ZORP_TOKEN", false},
		{first, "add ZORP_TOKEN", "already a secret", true},
		{"", "add EMPTY", "at least 8", true},
		{"", "add ZORP_TOKEN " + first, "accepts 1 arg", true},
		{"", "", "ZORP_TOKEN   Commands that you allow   reads", false},
		{"", "edit ZORP_TOKEN", "say what to change", true},
		{"", "edit ZORP_TOKEN --commands=false", "turned off", false},
		{"", "", "ZORP_TOKEN   Nowhere, turned off   reads", false},
		{second + "\r\n", "replace zorp_token", "replaced the value", false},
		{second, "replace OTHER", "no secret named", true},
		{first, "add WEB --site example.com --site http://localhost:3000", "saved WEB: https://example.com, http://localhost:3000", false},
		{first, "add BOTH --site example.com --commands", "saved BOTH: Commands that you allow, and https://example.com", false},
		{"", "edit WEB --description login", "WEB: https://example.com, http://localhost:3000", false},
		{"", "edit WEB --site=", "WEB: Nowhere, turned off", false},
		{"", "edit WEB --site *.example.com", "can't be used", true},
		{"", "remove WEB", "removed WEB", false},
		{"", "remove BOTH", "removed BOTH", false},
	} {
		out, err := runSecrets(t, step.in, strings.Fields(step.args)...)
		if err != nil {
			out += err.Error()
		}
		if (err != nil) != step.fails || !strings.Contains(out, step.want) || strings.Contains(out, first) || strings.Contains(out, second) {
			t.Errorf("secrets %.20s: error %t, want %t and %q, without the value", step.args, err != nil, step.fails, step.want)
		}
	}
	wantValue(t, "ZORP_TOKEN", second)
	if _, err := runSecrets(t, "", "remove", "ZORP_TOKEN"); err != nil {
		t.Fatal(err)
	}
	if all, err := app.Secrets(); err != nil || len(all) != 0 {
		t.Errorf("%d secrets are left, %v", len(all), err)
	}
}

func TestSecretFromATerminalIsHidden(t *testing.T) {
	const value = "hidden-value-zq53"
	secrettest.Use(t)
	t.Setenv(subproc.YieldsEnv, "")
	oldTerminal, oldRead := onTerminal, readHidden
	t.Cleanup(func() { onTerminal, readHidden = oldTerminal, oldRead })
	onTerminal = func(io.Reader) bool { return true }
	if out, err := runSecrets(t, value+"\n", "add", "A"); err == nil || !strings.Contains(err.Error(), "can't hide") || strings.Contains(out, value) {
		t.Errorf("a terminal that can't hide: %v", err)
	}
	readHidden = func(context.Context, io.Reader) (string, error) { return value, nil }
	if out, err := runSecrets(t, "", "add", "A"); err != nil || !strings.Contains(out, "stays hidden") || strings.Contains(out, value) {
		t.Errorf("a terminal: %v", err)
	}
	wantValue(t, "A", value)
	readHidden = func(context.Context, io.Reader) (string, error) { return "", errors.New("cancelled") }
	if _, err := runSecrets(t, "", "replace", "A"); err == nil {
		t.Error("Ctrl+C saved something")
	}
	wantValue(t, "A", value)
}

func TestCommandOfTheModelCannotChangeSecrets(t *testing.T) {
	secrettest.Use(t)
	secrettest.Add(t, "A", "model-value-zq54")
	t.Setenv(subproc.YieldsEnv, "1")
	for _, args := range [][]string{{"add", "B"}, {"replace", "A"}, {"edit", "A", "--commands"}, {"remove", "A"}} {
		if _, err := runSecrets(t, "another-value-zq55", args...); err == nil || !strings.Contains(err.Error(), "only the user") {
			t.Errorf("secrets %s: %v", args[0], err)
		}
	}
	wantValue(t, "A", "model-value-zq54")
}
