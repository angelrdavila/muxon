package signin

import (
	"bytes"
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

const (
	requestTimeout = 30 * time.Second
	maxReply       = 1 << 20
	clockSkew      = 5 * time.Minute
)

// client never follows a redirect, because that could send a secret to another site.
var client = &http.Client{
	Timeout:       requestTimeout,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

// serverError is an answer of the provider that refuses a request.
type serverError struct {
	status  int
	code    string
	message string
}

func (e *serverError) Error() string {
	return cmp.Or(e.message, e.code, "the server answered "+http.StatusText(e.status))
}

// final reports whether the same request can't succeed later.
func (e *serverError) final() bool {
	return e.status >= 400 && e.status < 500 && e.status != http.StatusRequestTimeout && e.status != http.StatusTooManyRequests
}

type tokenReply struct {
	AccessToken  string  `json:"access_token"`
	RefreshToken string  `json:"refresh_token"`
	IDToken      string  `json:"id_token"`
	Scope        string  `json:"scope"`
	ExpiresIn    float64 `json:"expires_in"`
}

func (r tokenReply) signIn(clientID string) config.SignIn {
	s := config.SignIn{ClientID: clientID, Access: r.AccessToken, Refresh: r.RefreshToken}
	if r.ExpiresIn > 0 {
		s.Expires = time.Now().Add(time.Duration(r.ExpiresIn * float64(time.Second))).UTC().Truncate(time.Second)
	}
	return s
}

func requestToken(ctx context.Context, address string, form url.Values) (tokenReply, error) {
	var reply tokenReply
	err := post(ctx, address, "application/x-www-form-urlencoded", []byte(form.Encode()), &reply)
	if err == nil && reply.AccessToken == "" {
		err = errors.New("the server returned no token")
	}
	return reply, err
}

// exchangeKey trades a code for an API key.
func exchangeKey(ctx context.Context, address, code, verifier string) (string, error) {
	body, err := json.Marshal(map[string]string{"code": code, "code_verifier": verifier, "code_challenge_method": "S256"})
	if err != nil {
		return "", err
	}
	var reply struct {
		Key string `json:"key"`
	}
	if err := post(ctx, address, "application/json", body, &reply); err != nil {
		return "", err
	}
	if reply.Key == "" {
		return "", errors.New("the server returned no key")
	}
	return reply.Key, nil
}

// post sends body and reads the answer into reply, unless that is nil.
func post(ctx context.Context, address, contentType string, body []byte, reply any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", contentType)
	return send(req, reply)
}

func send(req *http.Request, reply any) error {
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply))
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return readServerError(resp.StatusCode, data)
	}
	if reply == nil {
		return nil
	}
	if err := json.Unmarshal(data, reply); err != nil {
		return errors.New("the server answered something that is not JSON")
	}
	return nil
}

// readServerError reads the error of OAuth, whose code is a text, and the one of other
// APIs, which is an object.
func readServerError(status int, data []byte) error {
	out := &serverError{status: status}
	var wire struct {
		Error       json.RawMessage `json:"error"`
		Description string          `json:"error_description"`
	}
	if json.Unmarshal(data, &wire) != nil {
		return out
	}
	out.message = wire.Description
	if json.Unmarshal(wire.Error, &out.code) == nil {
		return out
	}
	var object struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	}
	if json.Unmarshal(wire.Error, &object) == nil {
		out.message = cmp.Or(out.message, object.Message)
		out.code, _ = object.Code.(string)
	}
	return out
}

// discover fills in the addresses that def leaves to the description of its issuer.
func discover(ctx context.Context, def config.SignInDef) (config.SignInDef, error) {
	if def.AuthorizeURL != "" && def.TokenURL != "" {
		return def, nil
	}
	found, err := describe(ctx, def.Issuer)
	if err != nil {
		return def, fmt.Errorf("read how %s signs in: %w", def.Issuer, err)
	}
	def.AuthorizeURL = cmp.Or(def.AuthorizeURL, found.AuthorizeURL)
	def.TokenURL = cmp.Or(def.TokenURL, found.TokenURL)
	def.RevokeURL = cmp.Or(def.RevokeURL, found.RevokeURL)
	return def, def.Check()
}

type description struct {
	Issuer       string `json:"issuer"`
	AuthorizeURL string `json:"authorization_endpoint"`
	TokenURL     string `json:"token_endpoint"`
	RevokeURL    string `json:"revocation_endpoint"`
}

// describe reads the published description of an issuer, at the place of OpenID Connect or
// at the one of OAuth.
func describe(ctx context.Context, issuer string) (description, error) {
	var failed error
	for _, name := range []string{"openid-configuration", "oauth-authorization-server"} {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(issuer, "/")+"/.well-known/"+name, nil)
		if err != nil {
			return description{}, err
		}
		var found description
		if err := send(req, &found); err != nil {
			failed = errors.Join(failed, err)
			continue
		}
		if strings.TrimRight(found.Issuer, "/") != strings.TrimRight(issuer, "/") {
			return description{}, errors.New("its description names another issuer")
		}
		for _, address := range []string{found.AuthorizeURL, found.TokenURL, found.RevokeURL} {
			if err := config.CheckPrivate(address); err != nil {
				return description{}, err
			}
		}
		return found, nil
	}
	return description{}, failed
}

// identifies reports whether the provider also says who the user is, with OpenID Connect.
func identifies(def config.SignInDef) bool { return slices.Contains(def.Scopes, "openid") }

// readIDToken checks who the provider says the user is and returns the name of the
// account. The token came straight from the provider over TLS, which OpenID Connect
// accepts in place of its signature (Core 1.0, 3.1.3.7).
func readIDToken(token, issuer, clientID, nonce string, now time.Time) (string, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return "", errors.New("the server returned an unknown kind of ID token")
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return "", errors.New("the ID token can't be read")
	}
	var claims struct {
		Issuer   string  `json:"iss"`
		Audience any     `json:"aud"`
		Expires  float64 `json:"exp"`
		Nonce    string  `json:"nonce"`
		Email    string  `json:"email"`
		Username string  `json:"preferred_username"`
		Name     string  `json:"name"`
	}
	if err := json.Unmarshal(data, &claims); err != nil {
		return "", errors.New("the ID token can't be read")
	}
	switch {
	case issuer != "" && strings.TrimRight(claims.Issuer, "/") != strings.TrimRight(issuer, "/"):
		return "", errors.New("the ID token is from another server")
	case !names(claims.Audience, clientID):
		return "", errors.New("the ID token is for another app")
	case claims.Nonce != nonce:
		return "", errors.New("the ID token belongs to another sign-in")
	case time.Unix(int64(claims.Expires), 0).Add(clockSkew).Before(now):
		return "", errors.New("the ID token has expired; check the clock of this computer")
	}
	return cmp.Or(claims.Email, claims.Username, claims.Name), nil
}

// names reports whether the audience of a token, a text or a list, has clientID.
func names(audience any, clientID string) bool {
	if list, ok := audience.([]any); ok {
		return slices.Contains(list, any(clientID))
	}
	return audience == any(clientID)
}
