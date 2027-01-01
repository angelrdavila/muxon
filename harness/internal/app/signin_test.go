package app

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// zorpSignIn sets up a provider that muxon does not know, where a user can sign in. more
// is added to what the catalog says of the sign-in.
func zorpSignIn(t *testing.T, more string) *testutil.AuthServer {
	t.Helper()
	server := testutil.NewAuthServer(t)
	setupProviders(t, fmt.Sprintf(`{"providers":{"zorp":{"title":"Zorp","base_url":"%[1]s/v1","api_key_env":"ZORP_KEY","sign_in":{%[2]s}}},
		"models":[{"id":"zorp-1","provider":"zorp","model":"org/two","input_per_m":1,"output_per_m":2}]}`,
		server.URL, strings.ReplaceAll(more, "URL", server.URL)))
	t.Setenv("ZORP_KEY", "")
	return server
}

const (
	standard = `"issuer":"URL","client_id":"muxon","scopes":["openid","models"],"plan":true`
	forAKey  = `"flow":"key","authorize_url":"URL/authorize","token_url":"URL/key"`
)

func signIn(t *testing.T, server *testutil.AuthServer) string {
	t.Helper()
	s, err := StartSignIn(t.Context(), "zorp")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	server.Visit(s.URL)
	said, err := s.Finish(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return said
}

func TestSignInAndConnect(t *testing.T) {
	server := zorpSignIn(t, standard)
	if zorp := info(t, "zorp"); zorp.Ready() || zorp.SignedIn || zorp.SignInLabel() != "Sign in to Zorp" {
		t.Errorf("before the sign-in: ready %t, %+v", zorp.Ready(), zorp)
	}
	if said := signIn(t, server); said != "Signed in to Zorp as ada@example.com." {
		t.Errorf("Finish() = %q", said)
	}
	if zorp := info(t, "zorp"); !zorp.Ready() || !zorp.SignedIn || zorp.Account != "ada@example.com" || zorp.KeyFrom != config.KeyNotFound {
		t.Errorf("after the sign-in: ready %t, %+v", zorp.Ready(), zorp)
	}

	conn, err := ConnectProvider(t.Context(), "zorp", "", ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if conn.Model != "org/two" || conn.ModelGuessed {
		t.Errorf("connected with %q, guessed %t, want the usual model", conn.Model, conn.ModelGuessed)
	}
	for _, model := range []string{"org/two", "org/new"} {
		if err := conn.SetModel(model); err != nil {
			t.Fatal(err)
		}
		if price := conn.ModelPrice(model); price != "included in your plan" {
			t.Errorf("the price of %s is %q", model, price)
		}
	}
	conn.Remember()
	if start := startConnection(t); start.Reconnect != "zorp" {
		t.Errorf("the next session starts with %+v", start)
	}

	said, err := SignOut(t.Context(), "zorp")
	if err != nil || said != "Signed out of Zorp." || len(server.Revoked) != 1 {
		t.Errorf("SignOut() = %q, %v; revoked %q", said, err, server.Revoked)
	}
	if zorp := info(t, "zorp"); zorp.Ready() || zorp.SignedIn {
		t.Errorf("after signing out: %+v", zorp)
	}
	if _, err := ConnectProvider(t.Context(), "zorp", "", ConnectOptions{}); err == nil {
		t.Error("connected after signing out")
	}
}

func TestConnectWithAModelOfTheAccount(t *testing.T) {
	server := zorpSignIn(t, standard)
	server.ModelList = `{"models":[{"slug":"z-best","visibility":"list"},{"slug":"a-small","visibility":"list"}]}`
	signIn(t, server)
	conn, err := ConnectProvider(t.Context(), "zorp", "", ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if conn.Model != "z-best" || !conn.ModelGuessed {
		t.Errorf("connected with %q, guessed %t, want the first model that the account may use", conn.Model, conn.ModelGuessed)
	}
	if err := conn.SetModel("a-small"); err != nil {
		t.Fatal(err)
	}
	conn.Remember()
	if conn, err = ConnectProvider(t.Context(), "zorp", "", ConnectOptions{}); err != nil || conn.Model != "a-small" || conn.ModelGuessed {
		t.Errorf("connected again with %q, guessed %t, %v, want the last model", conn.Model, conn.ModelGuessed, err)
	}

	server.Change(func(s *testutil.AuthServer) { s.ModelList = `{"models":[]}` })
	if _, err := ConnectProvider(t.Context(), "zorp", "", ConnectOptions{}); err == nil {
		t.Error("connected to an account without a model")
	}
}

func TestSignInComesBeforeAKeyAndANewKeyEndsIt(t *testing.T) {
	server := zorpSignIn(t, standard)
	t.Setenv("ZORP_KEY", "key-of-the-shell")
	signIn(t, server)
	if _, err := ConnectProvider(t.Context(), "zorp", "", ConnectOptions{}); err != nil {
		t.Fatalf("with a sign-in and a wrong key: %v", err)
	}
	t.Setenv("ZORP_KEY", "")
	if _, err := ConnectProvider(t.Context(), "zorp", "wrong", ConnectOptions{}); err == nil {
		t.Fatal("connected with a wrong key")
	}
	if !info(t, "zorp").SignedIn {
		t.Error("a wrong key ended the sign-in")
	}
	refresh, err := config.LoadSignIn("zorp")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := ConnectProvider(t.Context(), "zorp", refresh.Access, ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if price := conn.ModelPrice("org/two"); strings.Contains(price, "plan") {
		t.Errorf("with a key the price is %q", price)
	}
	if zorp := info(t, "zorp"); zorp.SignedIn || zorp.KeyFrom != config.KeyInKeyring {
		t.Errorf("after a new key: %+v", zorp)
	}

	signIn(t, server)
	if err := SaveKey(t.Context(), "zorp", "another"); err != nil {
		t.Fatal(err)
	}
	if info(t, "zorp").SignedIn {
		t.Error("a saved key left the sign-in")
	}
	signIn(t, server)
	if err := RemoveProvider(t.Context(), "zorp"); err != nil {
		t.Fatal(err)
	}
	if left, err := config.LoadSignIn("zorp"); left != (config.SignIn{}) || err != nil {
		t.Errorf("after removing the provider muxon keeps %+v, %v", left, err)
	}
}

func TestSignInForAKey(t *testing.T) {
	server := zorpSignIn(t, forAKey)
	if said := signIn(t, server); said != "Signed in to Zorp, and saved the key that it gave muxon." {
		t.Errorf("Finish() = %q", said)
	}
	zorp := info(t, "zorp")
	if zorp.SignedIn || zorp.KeyFrom != config.KeyInKeyring || !zorp.Ready() {
		t.Errorf("after the sign-in: %+v", zorp)
	}
	if _, err := ConnectProvider(t.Context(), "zorp", "", ConnectOptions{}); err != nil {
		t.Error(err)
	}
	t.Setenv("ZORP_KEY", "key-of-the-shell")
	if said := signIn(t, server); !strings.Contains(said, "ZORP_KEY, which comes first") {
		t.Errorf("Finish() with the variable = %q", said)
	}
}

func TestStartSignInErrors(t *testing.T) {
	setupProviders(t, `{"providers":{"zorp":{"base_url":"http://127.0.0.1:1/v1","sign_in":{"issuer":"http://127.0.0.1:1","client_id":"muxon"}}}}`)
	for id, want := range map[string]string{"nobody": "unknown provider", "anthropic": "needs an API key", "ollama": "needs an API key", "zorp": "sign in to zorp"} {
		if _, err := StartSignIn(t.Context(), id); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("StartSignIn(%q) = %v, want %q", id, err, want)
		}
	}
	for _, id := range []string{"nobody", "anthropic"} {
		if _, err := SignOut(t.Context(), id); err == nil {
			t.Errorf("SignOut(%q) = nil", id)
		}
	}
	if said, err := SignOut(t.Context(), "zorp"); err != nil || said != "You were not signed in to zorp." {
		t.Errorf("SignOut() without a sign-in = %q, %v", said, err)
	}
}

// TestShippedSignInPages checks what muxon sends to the providers that it ships, against
// their documentation.
func TestShippedSignInPages(t *testing.T) {
	setupProviders(t, "")
	for id, want := range map[string]struct {
		page   string
		values url.Values
		absent []string
	}{
		"openai": {
			page: "https://auth.openai.com/api/accounts/authorize",
			values: url.Values{
				"client_id": {"dynamic_agent_client"}, "agent_name_hint": {"muxon"}, "response_type": {"code"}, "resource": {"https://api.openai.com/v1"},
				"scope": {"openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"}, "code_challenge_method": {"S256"},
			},
			absent: []string{"login_hint", "callback_url"},
		},
		"openrouter": {
			page:   "https://openrouter.ai/auth",
			values: url.Values{"key_label": {"muxon"}, "code_challenge_method": {"S256"}},
			absent: []string{"client_id", "redirect_uri", "scope"},
		},
	} {
		s, err := StartSignIn(t.Context(), id)
		if err != nil {
			t.Errorf("%s: %v", id, err)
			continue
		}
		s.Close()
		page, err := url.Parse(s.URL)
		if err != nil {
			t.Fatal(err)
		}
		query := page.Query()
		for name, value := range want.values {
			if !slices.Equal(query[name], value) {
				t.Errorf("%s: %s = %q, want %q", id, name, query[name], value)
			}
		}
		for _, name := range want.absent {
			if query.Has(name) {
				t.Errorf("%s: the page got %s", id, name)
			}
		}
		if page.RawQuery = ""; page.String() != want.page {
			t.Errorf("%s: the page is %s, want %s", id, page, want.page)
		}
	}
}

// TestPlanRequests runs the shipped OpenAI sign-in against a server with the documented
// limits of the plan.
func TestPlanRequests(t *testing.T) {
	server := testutil.NewAuthServer(t)
	var paths []string
	server.ModelList = `{"models":[{"slug":"plan-model","visibility":"list"}]}`
	server.Reply = func(w http.ResponseWriter, path, body string) {
		paths = append(paths, path)
		if !strings.Contains(body, `"stream":true`) || !strings.Contains(body, `"store":false`) || strings.Contains(body, "max_output_tokens") {
			t.Errorf("the plan got %s", body)
		}
		_, _ = io.WriteString(w, `data: {"type":"response.completed","response":{"output":[{"type":"message","content":[{"type":"output_text","text":"OK"}]}],"usage":{"input_tokens":1000000,"output_tokens":1000000}}}`+"\n\n")
	}
	setupProviders(t, "")
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	def := *manifest.Providers["openai"].SignIn
	def.Issuer, def.AuthorizeURL, def.TokenURL, def.ClientID, def.Resource = server.URL, server.URL+"/authorize", server.URL+"/token", "new_app", server.URL+"/v1"
	def.BaseURL, def.Redirect = server.URL+"/v1", "http://127.0.0.1/auth/callback"
	if err := config.SaveProvider("openai", config.ProviderDef{SignIn: &def, BaseURL: "http://127.0.0.1:1/elsewhere"}); err != nil {
		t.Fatal(err)
	}
	s, err := StartSignIn(t.Context(), "openai")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	server.Visit(s.URL)
	if _, err := s.Finish(t.Context()); err != nil {
		t.Fatal(err)
	}
	conn, err := ConnectProvider(t.Context(), "openai", "", ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if conn.Model != "plan-model" || !slices.Equal(paths, []string{"/v1/responses"}) || conn.ModelPrice("plan-model") != "included in your plan" {
		t.Errorf("connected with %q over %q, price %q", conn.Model, paths, conn.ModelPrice("plan-model"))
	}
}
