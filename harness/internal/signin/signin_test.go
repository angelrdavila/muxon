package signin

import (
	"context"
	"encoding/base64"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func setup(t *testing.T) *testutil.AuthServer {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
	return testutil.NewAuthServer(t)
}

// zorp is a provider that muxon does not know, which publishes how it signs in.
func zorp(server *testutil.AuthServer) config.SignInDef {
	return config.SignInDef{Issuer: server.URL, ClientID: "muxon", Scopes: []string{"openid", "models"}, Resource: server.URL + "/v1"}
}

func agent(server *testutil.AuthServer) config.SignInDef {
	def := zorp(server)
	def.Flow, def.ClientID, def.Redirect = config.SignInOAuthAgent, "new_app", "http://127.0.0.1/auth/callback"
	return def
}

func start(t *testing.T, def config.SignInDef) *Attempt {
	t.Helper()
	a, err := Start(t.Context(), "zorp", "Zorp", def)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(a.Close)
	return a
}

// signIn signs in and saves that.
func signIn(t *testing.T, server *testutil.AuthServer, def config.SignInDef) config.SignIn {
	t.Helper()
	a := start(t, def)
	if status, text := server.Visit(a.URL); status != http.StatusOK || !strings.Contains(text, "go back to muxon") {
		t.Errorf("the browser shows %d %s", status, text)
	}
	result, err := a.Wait(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	a.Close()
	if err := Save(t.Context(), "zorp", def, result.SignIn); err != nil {
		t.Fatal(err)
	}
	return result.SignIn
}

func saved(t *testing.T) config.SignIn {
	t.Helper()
	s, err := config.LoadSignIn("zorp")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSignIn(t *testing.T) {
	server := setup(t)
	got := signIn(t, server, zorp(server))
	if got.Access == "" || got.Refresh == "" || got.ClientID != "muxon" || got.Account != "ada@example.com" || time.Until(got.Expires) < 50*time.Minute {
		t.Errorf("signed in with %+v", got)
	}
	if page := server.Pages[0]; page.Has("ext_agent_host_id") || page.Has("agent_name_hint") || page.Get("scope") != "openid models" {
		t.Errorf("the page got %v", page)
	}
}

func TestSignInForAKey(t *testing.T) {
	server := setup(t)
	a := start(t, config.SignInDef{
		Flow: config.SignInKey, AuthorizeURL: server.URL + "/authorize?theme=dark", TokenURL: server.URL + "/key",
		Redirect: "http://localhost/callback", Params: map[string]string{"key_label": "muxon"},
	})
	server.Visit(a.URL)
	result, err := a.Wait(t.Context())
	if err != nil || result.Key != "key-from-the-browser" {
		t.Errorf("Wait() = %+v, %v", result, err)
	}
	page := server.Pages[0]
	if page.Get("theme") != "dark" || page.Get("key_label") != "muxon" || !strings.HasPrefix(page.Get("callback_url"), "http://localhost:") {
		t.Errorf("the page got %v", page)
	}
}

func TestSignInOfAnInstallation(t *testing.T) {
	server := setup(t)
	def := agent(server)
	first := signIn(t, server, def)
	if first.ClientID != "app-1" {
		t.Fatalf("signed in as %q, want the id that the server gave", first.ClientID)
	}
	page := server.Pages[0]
	host := page.Get("ext_agent_host_id")
	if page.Get("agent_name_hint") != "muxon" || !strings.HasPrefix(host, "urn:uuid:") || !strings.HasSuffix(page.Get("redirect_uri"), "/auth/callback") {
		t.Errorf("the first page got %v", page)
	}

	server.Expire(true)
	if _, err := newSource("zorp", "Zorp", def).token(t.Context(), first.Access); err == nil {
		t.Fatal("a token after the end of the sign-in")
	}
	again := signIn(t, server, def)
	page = server.Pages[1]
	if again.ClientID != "app-1" || page.Get("client_id") != "app-1" || page.Has("agent_name_hint") || page.Get("ext_agent_host_id") != host || page.Get("login_hint") != "ada@example.com" {
		t.Errorf("the page after the end got %v", page)
	}

	other := signIn(t, server, def)
	if other.ClientID != "app-2" || server.Pages[2].Has("login_hint") {
		t.Errorf("signing in while signed in used %q and %v, want a new start for another account", other.ClientID, server.Pages[2])
	}
	if len(server.Revoked) != 1 || server.Revoked[0] != again.Refresh {
		t.Errorf("revoked %q, want the sign-in that was replaced", server.Revoked)
	}

	server.Expire(true)
	if _, err := newSource("zorp", "Zorp", def).token(t.Context(), other.Access); err == nil {
		t.Fatal("a token after the end of the sign-in")
	}
	given, slow := start(t, def), start(t, def)
	given.Close()
	if left := saved(t); left != (config.SignIn{}) {
		t.Errorf("after a sign-in that failed, muxon still knows %+v", left)
	}
	last := signIn(t, server, def)
	slow.Close()
	if left := saved(t); left != last {
		t.Errorf("an old sign-in that was given up left %+v, want %+v", left, last)
	}
}

func TestSignInRefused(t *testing.T) {
	server := setup(t)
	server.Deny = true
	a := start(t, zorp(server))
	server.Visit(a.URL)
	if _, err := a.Wait(t.Context()); err == nil || !strings.Contains(err.Error(), "did not allow") {
		t.Errorf("Wait() = %v", err)
	}

	server.Change(func(s *testutil.AuthServer) { s.Deny, s.Scope = false, "openid" })
	def := zorp(server)
	def.RequiredScope = "models"
	a = start(t, def)
	server.Visit(a.URL)
	if _, err := a.Wait(t.Context()); err == nil || !strings.Contains(err.Error(), "permission") {
		t.Errorf("Wait() without the scope = %v", err)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := start(t, zorp(server)).Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("Wait() after the user gave up = %v", err)
	}
}

func TestStrangersCanNotEndASignIn(t *testing.T) {
	server := setup(t)
	a := start(t, zorp(server))
	for _, query := range []string{"?code=evil&state=wrong", "?code=evil", "?error=access_denied&state=wrong", "?state=" + a.state, ""} {
		if status, _ := server.Visit(a.redirect + query); status != http.StatusBadRequest {
			t.Errorf("%q was answered with %d", query, status)
		}
	}
	if status, _ := server.Visit(strings.TrimSuffix(a.redirect, "/callback") + "/other?code=evil&state=" + a.state); status != http.StatusNotFound {
		t.Errorf("another path was answered with %d", status)
	}
	server.Visit(a.URL)
	if _, err := a.Wait(t.Context()); err != nil {
		t.Errorf("Wait() = %v", err)
	}
}

func TestPaste(t *testing.T) {
	server := setup(t)
	follow := *http.DefaultClient
	follow.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	// ended opens the page in a browser that can't come back to muxon.
	ended := func(a *Attempt) string {
		t.Helper()
		resp, err := follow.Get(a.URL)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		return resp.Header.Get("Location")
	}
	code := func(address string) string {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		return u.Query().Get("code")
	}
	a := start(t, agent(server))
	address := ended(a)
	for _, wrong := range []string{"", "two words", code(address), "https://example.com/?code=1&state=2"} {
		if err := a.Paste(wrong); err == nil {
			t.Errorf("Paste(%q) = nil", wrong)
		}
	}
	if err := a.Paste("  " + address + "\n"); err != nil {
		t.Fatal(err)
	}
	if result, err := a.Wait(t.Context()); err != nil || result.SignIn.ClientID != "app-1" {
		t.Errorf("Wait() = %+v, %v", result, err)
	}
	b := start(t, zorp(server))
	if err := b.Paste(code(ended(b))); err != nil {
		t.Fatal(err)
	}
	if _, err := b.Wait(t.Context()); err != nil {
		t.Errorf("Wait() after a pasted code = %v", err)
	}
}

func TestListenOnATakenPort(t *testing.T) {
	first, address, err := listen("http://127.0.0.1/callback", func(url.Values) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer first.close()
	second, other, err := listen(address, func(url.Values) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	defer second.close()
	if other == address || !strings.HasSuffix(other, "/callback") {
		t.Errorf("the second waits on %s, the first on %s", other, address)
	}
	for _, wrong := range []string{"https://127.0.0.1/", "http://example.com/callback", "http://0.0.0.0/"} {
		if _, _, err := listen(wrong, nil); err == nil {
			t.Errorf("listen(%q) = nil", wrong)
		}
	}
}

func api(t *testing.T, server *testutil.AuthServer, def config.SignInDef) *http.Client {
	t.Helper()
	transport, err := NewTransport("zorp", "Zorp", server.URL+"/v1", def)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: transport}
}

func ask(t *testing.T, client *http.Client, address string) (int, error) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPost, address, strings.NewReader("hello"))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer ")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	return resp.StatusCode, nil
}

func TestTransportRenewsTheSignIn(t *testing.T) {
	server := setup(t)
	server.Lifetime = time.Minute
	bodies := make(chan string, 100)
	server.Reply = func(_ http.ResponseWriter, _, body string) { bodies <- body }
	def := zorp(server)
	old := signIn(t, server, def)
	server.Change(func(s *testutil.AuthServer) { s.Lifetime = time.Hour })

	// Several muxons need a new token at the same moment.
	var wait sync.WaitGroup
	for range 4 {
		client := api(t, server, def)
		for range 3 {
			wait.Go(func() {
				if status, err := ask(t, client, server.URL+"/v1/chat"); status != http.StatusOK || err != nil {
					t.Errorf("the request got %d, %v", status, err)
				}
			})
		}
	}
	wait.Wait()
	if server.Refreshes != 1 {
		t.Errorf("the token was renewed %d times, want once", server.Refreshes)
	}
	if now := saved(t); now.Access == old.Access || now.Refresh == old.Refresh || now.Account != old.Account || now.ClientID != old.ClientID {
		t.Errorf("saved %+v after %+v", now, old)
	}

	server.Expire(false)
	if status, err := ask(t, api(t, server, def), server.URL+"/v1/chat"); status != http.StatusOK || err != nil {
		t.Errorf("after the server dropped the token the request got %d, %v", status, err)
	}
	close(bodies)
	for body := range bodies {
		if body != "hello" {
			t.Errorf("a request arrived with the body %q", body)
		}
	}
}

func TestTransportAfterTheEnd(t *testing.T) {
	server := setup(t)
	def := zorp(server)
	signIn(t, server, def)
	server.Expire(true)
	client := api(t, server, def)
	for range 2 {
		_, err := ask(t, client, server.URL+"/v1/chat")
		var refused *provider.APIError
		if !errors.As(err, &refused) || refused.Kind != provider.APIErrorRefused || !strings.Contains(refused.Message, "muxon auth login zorp") {
			t.Errorf("the request got %v", err)
		}
	}
	if left := saved(t); left.Active() || left.ClientID != "muxon" || left.Account == "" {
		t.Errorf("after the end muxon keeps %+v", left)
	}
}

func TestAServerThatIsDownDoesNotEndASignIn(t *testing.T) {
	server := setup(t)
	server.Lifetime = time.Minute
	def := zorp(server)
	old := signIn(t, server, def)
	server.Change(func(s *testutil.AuthServer) { s.Broken = true })
	if status, err := ask(t, api(t, server, def), server.URL+"/v1/chat"); status != http.StatusOK || err != nil {
		t.Errorf("a token that still works got %d, %v", status, err)
	}
	if err := config.SaveSignIn("zorp", config.SignIn{ClientID: old.ClientID, Refresh: old.Refresh}); err != nil {
		t.Fatal(err)
	}
	_, err := ask(t, api(t, server, def), server.URL+"/v1/chat")
	var refused *provider.APIError
	if err == nil || errors.As(err, &refused) {
		t.Errorf("without a token the request got %v, want an error that a retry can fix", err)
	}
	if !saved(t).Active() {
		t.Error("the sign-in is gone")
	}
}

func TestTransportKeepsTheTokenOnItsSite(t *testing.T) {
	server := setup(t)
	var got []string
	other := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get("Authorization"))
	}))
	t.Cleanup(other.Close)
	server.Reply = func(w http.ResponseWriter, _, _ string) {
		w.Header().Set("Location", other.URL)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}
	def := zorp(server)
	signIn(t, server, def)
	client := api(t, server, def)
	if _, err := ask(t, client, server.URL+"/v1/chat"); err != nil {
		t.Fatal(err)
	}
	if _, err := ask(t, client, other.URL); err != nil {
		t.Fatal(err)
	}
	for _, header := range got {
		if strings.Contains(header, "access") {
			t.Errorf("another site got %q", header)
		}
	}
	if len(got) != 2 {
		t.Errorf("the other site was asked %d times", len(got))
	}
	if _, err := NewTransport("zorp", "Zorp", "http://api.example.com/v1", def); err == nil {
		t.Error("a sign-in goes over plain http")
	}
}

func TestForget(t *testing.T) {
	server := setup(t)
	def := zorp(server)
	got := signIn(t, server, def)
	if revokeErr, err := Forget(t.Context(), "zorp", def); revokeErr != nil || err != nil {
		t.Fatal(revokeErr, err)
	}
	if len(server.Revoked) != 1 || server.Revoked[0] != got.Refresh || saved(t) != (config.SignIn{}) {
		t.Errorf("revoked %q, left %+v", server.Revoked, saved(t))
	}
	signIn(t, server, def)
	def.Issuer, def.AuthorizeURL, def.TokenURL = "", server.URL+"/authorize", server.URL+"/token"
	if revokeErr, err := Forget(t.Context(), "zorp", def); revokeErr == nil || err != nil || saved(t).Active() {
		t.Errorf("Forget() = %v, %v for a provider that can't end a sign-in", revokeErr, err)
	}
	if revokeErr, err := Forget(t.Context(), "zorp", def); revokeErr != nil || err != nil {
		t.Errorf("Forget() without a sign-in = %v, %v", revokeErr, err)
	}
}

func TestReadServerError(t *testing.T) {
	for body, want := range map[string]string{
		`{"error":"invalid_grant","error_description":"used up"}`:           "used up",
		`{"error":"invalid_grant"}`:                                         "invalid_grant",
		`{"error":{"code":"refresh_token_reused","message":"used before"}}`: "used before",
		`{"error":{"code":403,"message":"Invalid code"}}`:                   "Invalid code",
		`<html>`: "the server answered Bad Request",
	} {
		if got := readServerError(http.StatusBadRequest, []byte(body)).Error(); got != want {
			t.Errorf("readServerError(%s) = %q, want %q", body, got, want)
		}
	}
}

func TestReadIDToken(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	token := func(claims string) string {
		return "e30." + base64.RawURLEncoding.EncodeToString([]byte(claims)) + ".sig"
	}
	for claims, want := range map[string]string{
		`{"iss":"https://a.example","aud":"me","exp":1800000100,"nonce":"n","name":"Ada"}`:       "",
		`{"iss":"https://a.example","aud":["x","me"],"exp":1800000100,"nonce":"n","name":"Ada"}`: "",
		`{"iss":"https://b.example","aud":"me","exp":1800000100,"nonce":"n"}`:                    "another server",
		`{"iss":"https://a.example","aud":"you","exp":1800000100,"nonce":"n"}`:                   "another app",
		`{"iss":"https://a.example","aud":"me","exp":1800000100,"nonce":"x"}`:                    "another sign-in",
		`{"iss":"https://a.example","aud":"me","exp":1700000000,"nonce":"n"}`:                    "expired",
	} {
		name, err := readIDToken(token(claims), "https://a.example", "me", "n", now)
		if want == "" && (err != nil || name != "Ada") || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("readIDToken(%s) = %q, %v, want %q", claims, name, err, want)
		}
	}
	for _, broken := range []string{"", "a.b", "a.%%.c", "a.e30.c"} {
		if _, err := readIDToken(broken, "https://a.example", "me", "n", now); err == nil {
			t.Errorf("readIDToken(%q) = nil", broken)
		}
	}
}
