package tui

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// setupSignIn sets up a provider that muxon does not know, where a user can sign in.
// browser stands for the user's browser.
func setupSignIn(t *testing.T, browser func(server *testutil.AuthServer, address string) error) (*testutil.AuthServer, Model) {
	t.Helper()
	server, home := testutil.NewAuthServer(t), t.TempDir()
	t.Setenv("MUXON_HOME", home)
	t.Setenv("ZORP_KEY", "")
	config.SetSecretStore(config.NewMemoryKeyring())
	catalog := fmt.Sprintf(`{"providers":{"zorp":{"title":"Zorp","base_url":"%[1]s/v1","api_key_env":"ZORP_KEY","sign_in":{"label":"Enter the Zorp","issuer":"%[1]s","client_id":"muxon","scopes":["openid"]}}},
		"models":[{"id":"zorp-1","provider":"zorp","model":"org/two"}]}`, server.URL)
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	old := openBrowser
	openBrowser = func(address string) error { return browser(server, address) }
	t.Cleanup(func() {
		openBrowser = old
		config.SetSecretStore(nil)
	})
	m := NewModel(Options{Workspace: t.TempDir(), Trusted: true})
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	return server, m
}

func visit(server *testutil.AuthServer, address string) error {
	go server.Visit(address)
	return nil
}

// settle runs cmd and what follows from it, except for the blinking of the cursor.
func settle(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, next := range msg {
			m = settle(t, m, next)
		}
	case signInStarted, signInEnded, signInCopied, providerConnected:
		var next tea.Cmd
		m, next = update(m, msg)
		return settle(t, m, next)
	}
	return m
}

func typeKeys(m Model, keys ...string) (Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, key := range keys {
		msg := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)}
		switch key {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "ctrl+y":
			msg = tea.KeyMsg{Type: tea.KeyCtrlY}
		}
		m, cmd = update(m, msg)
	}
	return m, cmd
}

func TestSignInFromTheKeyPrompt(t *testing.T) {
	_, m := setupSignIn(t, visit)
	m.input.SetValue("/providers zorp")
	m, _ = typeKeys(m, "enter")
	if view := m.View(); !strings.Contains(view, "Enter the Zorp") || !strings.Contains(view, "or paste an API key") {
		t.Fatalf("the prompt does not offer the sign-in:\n%s", view)
	}
	m, cmd := typeKeys(m, "enter")
	if m.signIn == nil || !strings.Contains(m.View(), "opening your browser") {
		t.Fatalf("the sign-in did not start:\n%s", m.View())
	}
	m = settle(t, m, cmd)
	if m.signIn != nil || m.conn().Provider == nil || m.conn().Model != "org/two" {
		t.Fatalf("not connected after the sign-in: %s", m.transcriptText())
	}
	if text := m.transcriptText(); !strings.Contains(text, "Signed in to Zorp as ada@example.com") || strings.Contains(text, "access-") {
		t.Errorf("the transcript has %s", text)
	}
	m.input.SetValue("/providers")
	m, _ = typeKeys(m, "enter")
	if view := m.View(); !strings.Contains(view, "signed in") || !strings.Contains(view, "s sign in") {
		t.Errorf("the picker does not show the sign-in:\n%s", view)
	}
	if m, _ = typeKeys(m, "s"); m.signIn == nil {
		t.Error("s does not start another sign-in")
	}
	if m, _ = typeKeys(m, "esc"); m.signIn != nil {
		t.Error("esc does not end the sign-in")
	}
}

func TestSignInWithoutABrowser(t *testing.T) {
	server, m := setupSignIn(t, func(*testutil.AuthServer, string) error { return errors.New("no display") })
	copied, old := "", writeClipboard
	writeClipboard = func(text string) error { copied = text; return nil }
	t.Cleanup(func() { writeClipboard = old })
	m.input.SetValue("/providers zorp")
	m, cmd := typeKeys(m, "enter", "enter")
	var wait tea.Cmd
	for _, next := range cmd().(tea.BatchMsg) {
		if msg, ok := next().(signInStarted); ok {
			m, wait = update(m, msg)
		}
	}
	if !strings.Contains(m.View(), "no display") {
		t.Errorf("the view does not say that no browser opened:\n%s", m.View())
	}
	m, cmd = typeKeys(m, "ctrl+y")
	m = settle(t, m, cmd)
	if !strings.HasPrefix(copied, server.URL+"/authorize?") {
		t.Fatalf("copied %q", copied)
	}
	stay := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := stay.Get(copied)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	m, _ = typeKeys(m, "two words", "enter")
	if !strings.Contains(m.View(), "paste the whole address") {
		t.Errorf("a wrong paste is not explained:\n%s", m.View())
	}
	m, _ = typeKeys(m, resp.Header.Get("Location"), "enter")
	if m = settle(t, m, wait); m.conn().Provider == nil {
		t.Errorf("not connected: %s", m.transcriptText())
	}
}

func TestSignInThatFailsOrIsCancelled(t *testing.T) {
	server, m := setupSignIn(t, visit)
	server.Deny = true
	m.input.SetValue("/providers zorp")
	m, cmd := typeKeys(m, "enter", "enter")
	m = settle(t, m, cmd)
	if m.signIn != nil || !strings.Contains(m.transcriptText(), "did not allow") {
		t.Errorf("after a refusal: %s", m.transcriptText())
	}

	m.input.SetValue("/providers zorp")
	m, cmd = typeKeys(m, "enter", "enter")
	m, _ = typeKeys(m, "esc")
	before := m.transcriptText()
	if m = settle(t, m, cmd); m.signIn != nil || m.connecting != "" || m.transcriptText() != before {
		t.Errorf("after esc: %s", m.transcriptText())
	}
	if !strings.HasSuffix(strings.TrimSpace(before), "sign-in cancelled") {
		t.Errorf("esc is not confirmed: %s", before)
	}
}
