package testutil

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// AuthServer is a provider where a user can sign in, and that then answers requests. It
// checks what an app sends as strictly as the standards ask for.
type AuthServer struct {
	*httptest.Server
	t testing.TB

	mu sync.Mutex
	// Deny makes the user refuse, and Broken makes the token address fail for now.
	Deny, Broken bool
	// Lifetime is how long a token lives. Zero means an hour.
	Lifetime time.Duration
	// Scope replaces the scope that is granted.
	Scope string
	// ModelList is what the API answers for its models.
	ModelList string
	// Reply answers any other request to the API. It gets the body.
	Reply func(w http.ResponseWriter, path, body string)

	codes   map[string]url.Values
	access  string
	refresh string
	count   int
	// Clients counts the apps that were given an own id, Refreshes the renewed tokens
	// and Revoked has the tokens that were ended.
	Clients, Refreshes int
	Revoked            []string
	// Pages are the parameters of each visit to the page of the sign-in.
	Pages []url.Values
}

// NewAuthServer starts a server that ends with the test.
func NewAuthServer(t testing.TB) *AuthServer {
	t.Helper()
	s := &AuthServer{t: t, codes: map[string]url.Values{}, ModelList: `{"data":[{"id":"org/one"},{"id":"org/two"}]}`}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /.well-known/openid-configuration", s.describe)
	mux.HandleFunc("GET /authorize", s.authorize)
	mux.HandleFunc("POST /token", s.token)
	mux.HandleFunc("POST /key", s.key)
	mux.HandleFunc("POST /revoke", s.revoke)
	mux.HandleFunc("/v1/", s.api)
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

// Change changes the fields of s while it runs.
func (s *AuthServer) Change(change func(*AuthServer)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(s)
}

// Expire makes the server refuse the present access token, and the refresh token too if
// all is set.
func (s *AuthServer) Expire(all bool) {
	s.Change(func(s *AuthServer) {
		s.access = "expired"
		if all {
			s.refresh = "expired"
		}
	})
}

// Visit does what a user and a browser do: it opens the page, agrees and follows the way
// back to the app. It returns what the app shows then.
func (s *AuthServer) Visit(page string) (status int, text string) {
	s.t.Helper()
	resp, err := http.Get(page) //nolint:gosec,noctx // The address is of this test.
	if err != nil {
		s.t.Errorf("visit the page of the sign-in: %v", err)
		return 0, ""
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		s.t.Error(err)
	}
	return resp.StatusCode, string(body)
}

func (s *AuthServer) describe(w http.ResponseWriter, _ *http.Request) {
	s.reply(w, http.StatusOK, map[string]any{
		"issuer": s.URL, "authorization_endpoint": s.URL + "/authorize", "token_endpoint": s.URL + "/token", "revocation_endpoint": s.URL + "/revoke",
	})
}

func (s *AuthServer) authorize(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	query := r.URL.Query()
	s.Pages = append(s.Pages, query)
	target := query.Get("redirect_uri") + query.Get("callback_url")
	back, err := url.Parse(target)
	if err != nil || target == "" || query.Get("code_challenge") == "" || query.Get("code_challenge_method") != "S256" || query.Get("state") == "" {
		s.t.Errorf("the page of the sign-in got %v", query)
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	answer := back.Query()
	answer.Set("state", query.Get("state"))
	if s.Deny {
		answer.Set("error", "access_denied")
	} else {
		s.count++
		code := fmt.Sprintf("code-%d", s.count)
		if query.Get("client_id") == "new_app" {
			s.Clients++
			query.Set("client_id", fmt.Sprintf("app-%d", s.Clients))
			answer.Set("client_id", query.Get("client_id"))
		}
		s.codes[code] = query
		answer.Set("code", code)
	}
	back.RawQuery = answer.Encode()
	http.Redirect(w, r, back.String(), http.StatusFound)
}

func (s *AuthServer) proved(code, verifier string) (url.Values, bool) {
	page, ok := s.codes[code]
	delete(s.codes, code)
	sum := sha256.Sum256([]byte(verifier))
	return page, ok && page.Get("code_challenge") == base64.RawURLEncoding.EncodeToString(sum[:])
}

func (s *AuthServer) token(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Broken {
		s.reply(w, http.StatusServiceUnavailable, map[string]any{"error": "temporarily_unavailable"})
		return
	}
	refuse := func() {
		s.reply(w, http.StatusBadRequest, map[string]any{"error": "invalid_grant", "error_description": "this no longer works"})
	}
	var page url.Values
	switch r.PostFormValue("grant_type") {
	case "authorization_code":
		var ok bool
		page, ok = s.proved(r.PostFormValue("code"), r.PostFormValue("code_verifier"))
		if !ok || page.Get("client_id") != r.PostFormValue("client_id") || page.Get("redirect_uri") != r.PostFormValue("redirect_uri") || page.Get("resource") != r.PostFormValue("resource") {
			refuse()
			return
		}
	case "refresh_token":
		if r.PostFormValue("refresh_token") != s.refresh || r.PostFormValue("client_id") == "" {
			refuse()
			return
		}
		s.Refreshes++
	default:
		refuse()
		return
	}
	s.count++
	s.access, s.refresh = fmt.Sprintf("access-%d", s.count), fmt.Sprintf("refresh-%d", s.count)
	lifetime := s.Lifetime
	if lifetime == 0 {
		lifetime = time.Hour
	}
	answer := map[string]any{"access_token": s.access, "refresh_token": s.refresh, "token_type": "Bearer", "expires_in": lifetime.Seconds()}
	if page != nil {
		answer["scope"] = page.Get("scope")
		if s.Scope != "" {
			answer["scope"] = s.Scope
		}
		if strings.Contains(page.Get("scope"), "openid") {
			answer["id_token"] = s.idToken(page)
		}
	}
	s.reply(w, http.StatusOK, answer)
}

func (s *AuthServer) idToken(page url.Values) string {
	claims, err := json.Marshal(map[string]any{
		"iss": s.URL, "aud": []string{page.Get("client_id")}, "exp": time.Now().Add(time.Hour).Unix(), "nonce": page.Get("nonce"), "email": "ada@example.com",
	})
	if err != nil {
		s.t.Error(err)
	}
	return "e30." + base64.RawURLEncoding.EncodeToString(claims) + ".c2ln"
}

func (s *AuthServer) key(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var body map[string]string
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		s.t.Error(err)
	}
	if _, ok := s.proved(body["code"], body["code_verifier"]); !ok || body["code_challenge_method"] != "S256" {
		s.reply(w, http.StatusForbidden, map[string]any{"error": map[string]any{"code": 403, "message": "Invalid code"}})
		return
	}
	s.access = "key-from-the-browser"
	s.reply(w, http.StatusOK, map[string]any{"key": s.access, "user_id": nil})
}

func (s *AuthServer) revoke(_ http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Revoked = append(s.Revoked, r.PostFormValue("token"))
}

func (s *AuthServer) api(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		s.t.Error(err)
	}
	s.mu.Lock()
	allowed, list, reply := r.Header.Get("Authorization") == "Bearer "+s.access && s.access != "", s.ModelList, s.Reply
	s.mu.Unlock()
	switch {
	case !allowed:
		s.reply(w, http.StatusUnauthorized, map[string]any{"error": map[string]any{"message": "not signed in"}})
	case strings.HasSuffix(r.URL.Path, "/models"):
		_, _ = io.WriteString(w, list)
	case reply != nil:
		reply(w, r.URL.Path, string(body))
	default:
		_, _ = io.WriteString(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}
}

func (s *AuthServer) reply(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		s.t.Error(err)
	}
}
