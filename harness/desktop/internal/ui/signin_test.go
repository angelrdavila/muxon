package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// openSignIn shows the settings of a provider that muxon does not know, where a user can
// sign in. more is added to what the catalog says of the sign-in.
func openSignIn(t *testing.T, more string) (*testutil.AuthServer, *testWindow) {
	t.Helper()
	server := testutil.NewAuthServer(t)
	useHome(t, strings.ReplaceAll(`{"providers":{"zorp":{"base_url":"URL/v1","title":"Zorp","sign_in":{`+more+`}}}}`, "URL", server.URL))
	w := openSettings(t, "zorp")
	w.openURL = func(address string) error {
		go server.Visit(address)
		return nil
	}
	return server, w
}

const standardSignIn = `"issuer":"URL","client_id":"muxon","scopes":["openid"]`

func (w *testWindow) connectedWith(provider string) {
	w.t.Helper()
	w.wait("connection", func() bool {
		return w.settings.ready.Get() && !w.settings.listing && w.settings.connection().ProviderID == provider
	})
}

func TestSignInInTheSettings(t *testing.T) {
	server, w := openSignIn(t, standardSignIn)
	if text := w.text(); !strings.Contains(text, "Sign in to Zorp") || strings.Contains(text, "Stop waiting") || strings.Contains(text, "Sign out") {
		t.Fatalf("before the sign-in the page shows:\n%s", text)
	}
	w.press("settings-connect")
	if got := w.said(); got != "Sign in or paste a key first" {
		t.Errorf("without either it says %q", got)
	}
	w.click("settings-signin")
	w.connectedWith("zorp")
	if got := w.said(); got != "Signed in to Zorp as ada@example.com. Connected to Zorp with org/one. New chats start with it." {
		t.Errorf("after the sign-in it says %q", got)
	}
	text := w.text()
	if !strings.Contains(text, "You are signed in as ada@example.com.") || !strings.Contains(text, "Sign out") || strings.Contains(text, "access-") {
		t.Errorf("after the sign-in the page shows:\n%s", text)
	}
	w.press("settings-signout")
	if got := w.said(); got != "Signed out of Zorp." || w.provider("zorp").SignedIn || len(server.Revoked) != 1 {
		t.Errorf("after signing out it says %q; revoked %q", got, server.Revoked)
	}
}

func TestSignInForAKeyChangesTheOpenChat(t *testing.T) {
	_, w := openSignIn(t, `"flow":"key","authorize_url":"URL/authorize","token_url":"URL/key"`)
	w.show(newSession(t, scripted.New(scripted.FixtureFix())))
	w.click("settings-open")
	w.ready()
	w.settings.turnTo(page{provider: "zorp"})
	w.layout()
	w.click("settings-signin")
	w.connectedWith("zorp")
	if p := w.provider("zorp"); p.SignedIn || p.KeyFrom != config.KeyInKeyring {
		t.Errorf("after the sign-in: %+v", p)
	}
	if got := w.chat.session.Connection(); got.ProviderID != "zorp" {
		t.Errorf("the chat uses %q", got.ProviderID)
	}
	if text := w.text(); strings.Contains(text, "key-from-the-browser") {
		t.Errorf("the window shows the key:\n%s", text)
	}
}

func TestStopWaitingForASignIn(t *testing.T) {
	server, w := openSignIn(t, standardSignIn)
	w.openURL = func(string) error { return errors.New("no browser here") }
	waits := func() bool { return w.settings.signIn.waiting.Get() }
	w.click("settings-signin")
	w.wait("page of the sign-in", waits)
	w.layout()
	if got := w.said(); !strings.Contains(got, "no browser here") {
		t.Errorf("without a browser it says %q", got)
	}
	w.click("settings-signin-copy")
	if !strings.HasPrefix(w.clipboard.text, server.URL+"/authorize?") {
		t.Errorf("copied %q", w.clipboard.text)
	}
	w.press("settings-signin-stop")
	if got := w.said(); got != "muxon stopped waiting. You did not sign in." || waits() || w.provider("zorp").SignedIn {
		t.Errorf("after stopping it says %q", got)
	}

	w.click("settings-signin")
	w.wait("page of the sign-in", waits)
	w.click("settings-close")
	w.ready()
	if waits() || len(w.problems()) > 0 {
		t.Errorf("after closing the settings the sign-in waits: %t; errors %v", waits(), w.problems())
	}

	server.Change(func(s *testutil.AuthServer) { s.Deny = true })
	w.openURL = func(address string) error {
		go server.Visit(address)
		return nil
	}
	w.click("settings-open")
	w.ready()
	w.press("settings-signin")
	if got := w.said(); !strings.Contains(got, "did not allow") {
		t.Errorf("after a refusal it says %q", got)
	}
}
