package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// setupSignIn sets up a provider that muxon does not know, where a user can sign in, and
// returns a function that runs muxon on a terminal with what the user types.
func setupSignIn(t *testing.T) (*testutil.AuthServer, func(in io.Reader, args ...string) (string, error)) {
	t.Helper()
	server, home := testutil.NewAuthServer(t), t.TempDir()
	t.Setenv("MUXON_HOME", home)
	t.Setenv("ZORP_KEY", "")
	config.SetSecretStore(config.NewMemoryKeyring())
	catalog := fmt.Sprintf(`{"providers":{"zorp":{"title":"Zorp","base_url":"%[1]s/v1","api_key_env":"ZORP_KEY","sign_in":{"issuer":"%[1]s","client_id":"muxon","scopes":["openid"]}},
		"plain":{"base_url":"%[1]s/v1"}}}`, server.URL)
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	oldPage, oldTerminal := openPage, onTerminal
	onTerminal = func(io.Reader) bool { return true }
	openPage = func(address string) error {
		go server.Visit(address)
		return nil
	}
	t.Cleanup(func() {
		openPage, onTerminal = oldPage, oldTerminal
		config.SetSecretStore(nil)
	})
	return server, func(in io.Reader, args ...string) (string, error) {
		var out bytes.Buffer
		rootCmd.SetArgs(args)
		rootCmd.SetIn(in)
		rootCmd.SetOut(&out)
		rootCmd.SetErr(&out)
		defer func() {
			rootCmd.SetArgs(nil)
			rootCmd.SetIn(nil)
			rootCmd.SetOut(nil)
			rootCmd.SetErr(nil)
			for _, name := range []string{"key", "browser"} {
				flag := authLoginCmd.Flags().Lookup(name)
				if err := flag.Value.Set(flag.DefValue); err != nil {
					t.Error(err)
				}
				flag.Changed = false
			}
		}()
		err := rootCmd.Execute()
		return out.String(), err
	}
}

func signedIn(t *testing.T) bool {
	t.Helper()
	active, err := config.SignedIn("zorp")
	if err != nil {
		t.Fatal(err)
	}
	return active
}

func TestAuthLoginInTheBrowser(t *testing.T) {
	_, run := setupSignIn(t)
	out, err := run(strings.NewReader("\n"), "auth", "login", "zorp")
	if err != nil || !signedIn(t) {
		t.Fatalf("auth login = %q, %v", out, err)
	}
	for _, want := range []string{"Sign in to Zorp: press Enter", "/authorize?", "Signed in to Zorp as ada@example.com.", "/providers zorp"} {
		if !strings.Contains(out, want) {
			t.Errorf("auth login does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "access-") || strings.Contains(out, "refresh-") {
		t.Errorf("auth login shows a token:\n%s", out)
	}
	if out, err = run(strings.NewReader(""), "auth", "logout", "zorp"); err != nil || !strings.Contains(out, "Signed out of Zorp.") || signedIn(t) {
		t.Errorf("auth logout = %q, %v", out, err)
	}
	if out, err = run(strings.NewReader(""), "auth", "logout", "zorp"); err != nil || !strings.Contains(out, "no sign-in and no saved key") {
		t.Errorf("a second auth logout = %q, %v", out, err)
	}
}

func TestAuthLoginWithAPastedAddress(t *testing.T) {
	_, run := setupSignIn(t)
	in, typed := io.Pipe()
	t.Cleanup(func() { _ = typed.Close() })
	stay := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	openPage = func(address string) error {
		go func() {
			resp, err := stay.Get(address)
			if err != nil {
				t.Error(err)
				return
			}
			_ = resp.Body.Close()
			fmt.Fprintf(typed, "https://example.com/?code=1&state=2\n%s\n", resp.Header.Get("Location"))
		}()
		return errors.New("no browser here")
	}
	out, err := run(in, "auth", "login", "zorp", "--browser")
	if err != nil || !signedIn(t) {
		t.Fatalf("auth login = %q, %v", out, err)
	}
	for _, want := range []string{"no browser here", "belongs to another sign-in", "Signed in to Zorp"} {
		if !strings.Contains(out, want) {
			t.Errorf("auth login does not say %q:\n%s", want, out)
		}
	}
}

func TestAuthLoginWithAKey(t *testing.T) {
	_, run := setupSignIn(t)
	if out, err := run(strings.NewReader("typed\n"), "auth", "login", "zorp"); err != nil || signedIn(t) {
		t.Fatalf("auth login with a typed key = %q, %v", out, err)
	}
	if out, err := run(strings.NewReader("\n"), "auth", "login", "plain"); err == nil || strings.Contains(out, "browser") {
		t.Errorf("auth login without a key for a provider without a sign-in = %q, %v", out, err)
	}
	onTerminal = func(io.Reader) bool { return false }
	openPage = func(string) error {
		t.Error("a script opened the browser")
		return nil
	}
	for in, want := range map[string]string{"piped\n": "piped", "no end of line": "no end of line"} {
		if out, err := run(strings.NewReader(in), "auth", "login", "zorp"); err != nil {
			t.Errorf("auth login with a piped key = %q, %v", out, err)
		}
		if key, err := config.SavedProviderKey("zorp"); key != want || err != nil {
			t.Errorf("saved %q, %v, want %q", key, err, want)
		}
	}
	if _, err := run(strings.NewReader("\n"), "auth", "login", "zorp"); err == nil {
		t.Error("auth login took an empty key from a script")
	}
	t.Setenv("ZORP_KEY", "key-of-the-shell")
	out, err := run(strings.NewReader(""), "auth", "logout", "zorp")
	if err != nil || !strings.Contains(out, "Deleted the saved key") || !strings.Contains(out, "environment variable ZORP_KEY") {
		t.Errorf("auth logout = %q, %v", out, err)
	}
}
