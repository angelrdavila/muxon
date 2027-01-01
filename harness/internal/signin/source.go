package signin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/filelock"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const (
	// early is how long before its end a token is replaced.
	early      = 5 * time.Minute
	lockWait   = time.Minute
	revokeWait = 10 * time.Second
)

// source gives the present token of a sign-in and replaces it in time.
type source struct {
	providerID, title string
	def               config.SignInDef
	// turn has one place, for the request that reads or changes held.
	turn chan struct{}
	held config.SignIn
}

func newSource(providerID, title string, def config.SignInDef) *source {
	return &source{providerID: providerID, title: title, def: def, turn: make(chan struct{}, 1)}
}

func usable(s config.SignIn, refused string, margin time.Duration) bool {
	return s.Access != "" && s.Access != refused && (s.Expires.IsZero() || time.Until(s.Expires) > margin)
}

// token returns a token that the provider should accept. refused is one that it did not
// accept, or empty.
func (s *source) token(ctx context.Context, refused string) (string, error) {
	select {
	case s.turn <- struct{}{}:
		defer func() { <-s.turn }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	if usable(s.held, refused, early) {
		return s.held.Access, nil
	}
	saved, err := config.LoadSignIn(s.providerID)
	if err != nil {
		return "", err
	}
	if !usable(saved, refused, early) {
		if saved, err = s.renew(ctx, refused); err != nil {
			return "", err
		}
	}
	s.held = saved
	return saved.Access, nil
}

// renew trades the refresh token for new ones. A provider may accept each refresh token
// only once, so one muxon does it at a time, and the others use what it saved.
func (s *source) renew(ctx context.Context, refused string) (config.SignIn, error) {
	var out config.SignIn
	err := locked(ctx, s.providerID, func() error {
		saved, err := config.LoadSignIn(s.providerID)
		if err != nil {
			return err
		}
		if usable(saved, refused, early) {
			out = saved
			return nil
		}
		if saved.Refresh == "" {
			return s.end(saved)
		}
		fresh, err := s.refresh(ctx, saved)
		var no *serverError
		switch {
		case errors.As(err, &no) && no.final():
			slog.Warn("a sign-in ended", "provider", s.providerID, "code", no.code)
			return s.end(saved)
		case err != nil && usable(saved, refused, 0):
			slog.Warn("a sign-in could not be renewed yet", "provider", s.providerID, "err", err)
			out = saved
			return nil
		case err != nil:
			return fmt.Errorf("renew the sign-in to %s: %w", s.title, err)
		}
		out = fresh
		if err := config.SaveSignIn(s.providerID, fresh); err != nil {
			slog.Warn("a renewed sign-in is not saved, so the next session may have to sign in again", "provider", s.providerID, "err", err)
		}
		return nil
	})
	return out, err
}

func (s *source) refresh(ctx context.Context, saved config.SignIn) (config.SignIn, error) {
	def, err := discover(ctx, s.def)
	if err != nil {
		return config.SignIn{}, err
	}
	form := url.Values{"grant_type": {"refresh_token"}, "client_id": {saved.ClientID}, "refresh_token": {saved.Refresh}}
	if def.Resource != "" {
		form.Set("resource", def.Resource)
	}
	reply, err := requestToken(ctx, def.TokenURL, form)
	if err != nil {
		return config.SignIn{}, err
	}
	fresh := reply.signIn(saved.ClientID)
	fresh.Account = saved.Account
	if fresh.Refresh == "" {
		fresh.Refresh = saved.Refresh
	}
	return fresh, nil
}

// end forgets the tokens that no longer work, but not who was signed in, and returns the
// error for the user.
func (s *source) end(saved config.SignIn) error {
	if saved.Active() {
		saved.Access, saved.Refresh, saved.Expires = "", "", time.Time{}
		if err := config.SaveSignIn(s.providerID, saved); err != nil {
			slog.Warn("an ended sign-in is not removed", "provider", s.providerID, "err", err)
		}
	}
	return &provider.APIError{
		Kind: provider.APIErrorRefused, StatusCode: http.StatusUnauthorized,
		Message: fmt.Sprintf("the sign-in to %s has ended. Sign in again in the provider settings, or with: muxon auth login %s", s.title, s.providerID),
	}
}

// Save keeps a new sign-in, and asks the provider to end the one that it replaces.
func Save(ctx context.Context, providerID string, def config.SignInDef, signIn config.SignIn) error {
	var old config.SignIn
	err := locked(ctx, providerID, func() error {
		var loadErr error
		if old, loadErr = config.LoadSignIn(providerID); loadErr != nil {
			slog.Warn("the last sign-in can't be read, so it is only replaced here", "provider", providerID, "err", loadErr)
		}
		return config.SaveSignIn(providerID, signIn)
	})
	if err != nil || !old.Active() {
		return err
	}
	if err := revoke(ctx, def, old); err != nil {
		slog.Warn("the provider did not end the last sign-in", "provider", providerID, "err", err)
	}
	return nil
}

// Forget removes the sign-in from this computer and asks the provider to end it.
// revokeErr says why the provider could not be asked, or that it did not agree.
func Forget(ctx context.Context, providerID string, def config.SignInDef) (revokeErr, err error) {
	var saved config.SignIn
	err = locked(ctx, providerID, func() error {
		var loadErr error
		if saved, loadErr = config.LoadSignIn(providerID); loadErr != nil {
			revokeErr = loadErr
		}
		return config.DeleteSignIn(providerID)
	})
	if err != nil || !saved.Active() || revokeErr != nil {
		return revokeErr, err
	}
	return revoke(ctx, def, saved), nil
}

// forgetEnded removes what is left of a sign-in that ended. It leaves one alone that the
// user made since then.
func forgetEnded(providerID string) error {
	return locked(context.Background(), providerID, func() error {
		saved, err := config.LoadSignIn(providerID)
		if err != nil || saved.Active() {
			return err
		}
		return config.DeleteSignIn(providerID)
	})
}

func revoke(ctx context.Context, def config.SignInDef, saved config.SignIn) error {
	ctx, cancel := context.WithTimeout(ctx, revokeWait)
	defer cancel()
	address := def.RevokeURL
	if address == "" && def.Issuer != "" {
		found, err := describe(ctx, def.Issuer)
		if err != nil {
			return err
		}
		address = found.RevokeURL
	}
	if address == "" {
		return errors.New("it has no way to end a sign-in")
	}
	form := url.Values{"token": {saved.Refresh}, "token_type_hint": {"refresh_token"}, "client_id": {saved.ClientID}}
	if saved.Refresh == "" {
		form.Set("token", saved.Access)
		form.Set("token_type_hint", "access_token")
	}
	return post(ctx, address, "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
}

// locked runs do while no other muxon changes the sign-in to a provider.
func locked(ctx context.Context, providerID string, do func() error) (err error) {
	home, err := config.MuxonHome()
	if err != nil {
		return err
	}
	folder := filepath.Join(home, "locks")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return err
	}
	// The id of a provider can have characters that no file name may have.
	sum := sha256.Sum256([]byte(providerID))
	file, err := os.OpenFile(filepath.Join(folder, "sign-in-"+hex.EncodeToString(sum[:8])), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	wait, cancel := context.WithTimeout(ctx, lockWait)
	defer cancel()
	if err := filelock.Lock(wait, file); err != nil {
		return fmt.Errorf("wait for another muxon that signs in: %w", err)
	}
	return do()
}

// Transport sends requests with the sign-in to a provider.
type Transport struct {
	base   http.RoundTripper
	origin string
	source *source
}

// NewTransport returns a transport for the API at baseURL. Requests to other sites go out
// without the sign-in.
func NewTransport(providerID, title, baseURL string, def config.SignInDef) (*Transport, error) {
	address, err := url.Parse(baseURL)
	if err != nil {
		return nil, err
	}
	if err := config.CheckPrivate(baseURL); err != nil {
		return nil, err
	}
	return &Transport{base: http.DefaultTransport, origin: origin(address), source: newSource(providerID, title, def)}, nil
}

func origin(u *url.URL) string { return u.Scheme + "://" + u.Host }

// RoundTrip implements [http.RoundTripper]. When the server refuses a token, it tries once
// more with a new one.
func (t *Transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if origin(req.URL) != t.origin {
		return t.base.RoundTrip(req)
	}
	token, err := t.source.token(req.Context(), "")
	if err != nil {
		return nil, errors.Join(err, closeBody(req.Body))
	}
	resp, err := t.base.RoundTrip(withToken(req, token, req.Body))
	if err != nil || resp.StatusCode != http.StatusUnauthorized || req.Body != nil && req.GetBody == nil {
		return resp, err
	}
	fresh, err := t.source.token(req.Context(), token)
	if err != nil {
		return nil, errors.Join(err, resp.Body.Close())
	}
	_, _ = io.CopyN(io.Discard, resp.Body, maxReply) // Only so that the connection can be used again.
	if err := resp.Body.Close(); err != nil {
		return nil, err
	}
	var body io.ReadCloser
	if req.GetBody != nil {
		if body, err = req.GetBody(); err != nil {
			return nil, err
		}
	}
	return t.base.RoundTrip(withToken(req, fresh, body))
}

func closeBody(body io.Closer) error {
	if body == nil {
		return nil
	}
	return body.Close()
}

func withToken(req *http.Request, token string, body io.ReadCloser) *http.Request {
	out := req.Clone(req.Context())
	out.Body = body
	out.Header.Del("X-Api-Key")
	out.Header.Set("Authorization", "Bearer "+token)
	return out
}
