// Package signin signs a user in to a model provider in the browser, and sends requests
// with what the provider returned.
//
// It follows OAuth 2.0 for native apps (RFC 8252): the browser of the user shows the page
// of the provider, which returns to an address on this computer. What is special about a
// provider is in its [config.SignInDef].
package signin

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

const (
	// waitLimit is how long a user may take in the browser.
	waitLimit = 10 * time.Minute
	// appName is how muxon calls itself on the page of the provider.
	appName = "muxon"
)

// Attempt is a sign-in that waits for the user in the browser. End it with
// [Attempt.Close].
type Attempt struct {
	// URL is the page of the provider that the user has to open.
	URL string

	providerID, title string
	def               config.SignInDef
	verifier          string
	state, nonce      string
	redirect          string
	// clientID is empty until the provider gives this installation one.
	clientID string
	// again is set when the user was signed in before and that ended.
	again, done bool
	listener    *listener
	answers     chan answer
}

// answer is what the browser brought back.
type answer struct {
	code, clientID string
	err            error
}

// Result is what a sign-in brought: an API key, or a sign-in to save with [Save].
type Result struct {
	Key    string
	SignIn config.SignIn
}

// Start prepares a sign-in to a provider and waits for the browser from then on. title is
// the name of the provider for people.
func Start(ctx context.Context, providerID, title string, def config.SignInDef) (*Attempt, error) {
	if err := def.Check(); err != nil {
		return nil, err
	}
	def, err := discover(ctx, def)
	if err != nil {
		return nil, err
	}
	a := &Attempt{
		providerID: providerID, title: title, def: def,
		verifier: random(), state: random(), nonce: random(), answers: make(chan answer, 1),
	}
	saved, err := config.LoadSignIn(providerID)
	if err != nil {
		slog.Warn("the sign-in starts without what is known of the last one", "provider", providerID, "err", err)
	}
	// Who is still signed in and does it again may want another account.
	if saved.Active() {
		saved = config.SignIn{}
	}
	a.again = saved.ClientID != ""
	if a.clientID = def.ClientID; def.Flow == config.SignInOAuthAgent {
		a.clientID = saved.ClientID
	}
	if a.listener, a.redirect, err = listen(def.Redirect, a.take); err != nil {
		return nil, fmt.Errorf("wait for the browser: %w", err)
	}
	if a.URL, err = a.address(saved.Account); err != nil {
		a.Close()
		return nil, err
	}
	return a, nil
}

// address is the page of the provider with everything that it needs to know.
func (a *Attempt) address(account string) (string, error) {
	page, err := url.Parse(a.def.AuthorizeURL)
	if err != nil {
		return "", err
	}
	query := page.Query()
	for name, value := range a.def.Params {
		query.Set(name, value)
	}
	query.Set("code_challenge", challenge(a.verifier))
	query.Set("code_challenge_method", "S256")
	query.Set("state", a.state)
	if a.def.GivesKey() {
		query.Set("callback_url", a.redirect)
		page.RawQuery = query.Encode()
		return page.String(), nil
	}
	query.Set("response_type", "code")
	query.Set("client_id", cmp.Or(a.clientID, a.def.ClientID))
	query.Set("redirect_uri", a.redirect)
	if len(a.def.Scopes) > 0 {
		query.Set("scope", strings.Join(a.def.Scopes, " "))
	}
	if a.def.Resource != "" {
		query.Set("resource", a.def.Resource)
	}
	if identifies(a.def) {
		query.Set("nonce", a.nonce)
		if account != "" {
			query.Set("login_hint", account)
		}
	}
	if a.def.Flow == config.SignInOAuthAgent {
		host, err := config.InstallID()
		if err != nil {
			return "", fmt.Errorf("name this installation: %w", err)
		}
		query.Set("ext_agent_host_id", "urn:uuid:"+host)
		if a.clientID == "" {
			query.Set("agent_name_hint", appName)
		}
	}
	page.RawQuery = query.Encode()
	return page.String(), nil
}

// take reads the parameters with which the browser came back. It returns an error if they
// do not belong to this sign-in, which then goes on.
func (a *Attempt) take(query url.Values) error {
	state, refused := query.Get("state"), query.Get("error")
	if state != a.state && (state != "" || refused == "") {
		return errors.New("this address belongs to another sign-in")
	}
	got := answer{code: query.Get("code"), clientID: query.Get("client_id")}
	switch {
	case refused == "access_denied":
		got.err = fmt.Errorf("%s says that you did not allow the sign-in", a.title)
	case refused != "":
		got.err = fmt.Errorf("%s refused the sign-in: %s", a.title, cmp.Or(query.Get("error_description"), refused))
	case got.code == "":
		return errors.New("this address has no code for the sign-in")
	}
	a.give(got)
	return nil
}

func (a *Attempt) give(got answer) {
	select {
	case a.answers <- got:
	default:
	}
}

// Paste takes what the user copied from a browser that can't reach this computer: the
// address on which it ended, or the code that the provider shows.
func (a *Attempt) Paste(text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return errors.New("paste the address on which the browser ended")
	}
	if strings.Contains(text, "://") {
		page, err := url.Parse(text)
		if err != nil {
			return errors.New("this is not a web address")
		}
		return a.take(page.Query())
	}
	if strings.ContainsAny(text, " \t\r\n?&") {
		return errors.New("paste the whole address on which the browser ended, or only the code")
	}
	if a.def.Flow == config.SignInOAuthAgent && a.clientID == "" {
		return errors.New("paste the whole address on which the browser ended, not only the code")
	}
	a.give(answer{code: text})
	return nil
}

// Wait waits for the user and returns what the provider gave.
func (a *Attempt) Wait(ctx context.Context) (Result, error) {
	ctx, cancel := context.WithTimeoutCause(ctx, waitLimit, errors.New("nobody signed in, so muxon stopped waiting"))
	defer cancel()
	select {
	case <-ctx.Done():
		return Result{}, context.Cause(ctx)
	case got := <-a.answers:
		if got.err != nil {
			return Result{}, got.err
		}
		result, err := a.exchange(ctx, got)
		a.done = err == nil
		return result, err
	}
}

// Close stops waiting for the browser. After a sign-in that failed, the next one starts
// without what muxon knew of the user, because the provider may have forgotten that.
func (a *Attempt) Close() {
	a.listener.close()
	if a.done || !a.again {
		return
	}
	if err := forgetEnded(a.providerID); err != nil {
		slog.Warn("an ended sign-in is not removed", "provider", a.providerID, "err", err)
	}
}

func (a *Attempt) exchange(ctx context.Context, got answer) (Result, error) {
	if a.def.GivesKey() {
		key, err := exchangeKey(ctx, a.def.TokenURL, got.code, a.verifier)
		if err != nil {
			return Result{}, fmt.Errorf("get a key from %s: %w", a.title, err)
		}
		return Result{Key: key}, nil
	}
	clientID := a.clientID
	if clientID == "" {
		if clientID = got.clientID; clientID == "" {
			return Result{}, fmt.Errorf("%s did not give this installation a client id", a.title)
		}
	}
	form := url.Values{
		"grant_type": {"authorization_code"}, "client_id": {clientID}, "code": {got.code},
		"code_verifier": {a.verifier}, "redirect_uri": {a.redirect},
	}
	if a.def.Resource != "" {
		form.Set("resource", a.def.Resource)
	}
	reply, err := requestToken(ctx, a.def.TokenURL, form)
	if err != nil {
		return Result{}, fmt.Errorf("sign in to %s: %w", a.title, err)
	}
	if scope := a.def.RequiredScope; scope != "" && reply.Scope != "" && !hasWord(reply.Scope, scope) {
		return Result{}, fmt.Errorf("%s signed you in but did not give muxon the permission to send requests for you; sign in again and allow it, or use an API key", a.title)
	}
	signIn := reply.signIn(clientID)
	if identifies(a.def) && reply.IDToken != "" {
		if signIn.Account, err = readIDToken(reply.IDToken, a.def.Issuer, clientID, a.nonce, time.Now()); err != nil {
			return Result{}, fmt.Errorf("sign in to %s: %w", a.title, err)
		}
	}
	return Result{SignIn: signIn}, nil
}

func hasWord(text, word string) bool {
	for _, field := range strings.Fields(text) {
		if field == word {
			return true
		}
	}
	return false
}

// random returns a secret of 256 bits as text for an address.
func random() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b) // It never fails; see [rand.Read].
	return base64.RawURLEncoding.EncodeToString(b)
}

func challenge(verifier string) string {
	sum := sha256.Sum256([]byte(verifier))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}
