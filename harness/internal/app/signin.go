package app

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/signin"
)

// CanSignIn reports whether the user can sign in to the provider in the browser.
func (c ProviderChoice) CanSignIn() bool { return !c.Local && c.Def.SignIn != nil }

// SignInLabel is the text for what starts a sign-in.
func (c ProviderChoice) SignInLabel() string {
	if !c.CanSignIn() {
		return ""
	}
	return cmp.Or(c.Def.SignIn.Label, "Sign in to "+c.Title)
}

// SignedIn reports whether the user is signed in. [LoadSettings] also tells why that
// can't be read.
func (c ProviderChoice) SignedIn() bool {
	if !c.CanSignIn() || c.Def.SignIn.GivesKey() {
		return false
	}
	active, err := config.SignedIn(c.ID)
	return err == nil && active
}

// SignIn is a sign-in that waits for the user in the browser. End it with [SignIn.Close].
type SignIn struct {
	// URL is the page that the user has to open.
	URL string

	choice  ProviderChoice
	attempt *signin.Attempt
}

// StartSignIn prepares a sign-in to a provider.
func StartSignIn(ctx context.Context, providerID string) (*SignIn, error) {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return nil, err
	}
	choice, ok := findChoice(manifest, providerID)
	switch {
	case !ok:
		return nil, fmt.Errorf("unknown provider %q", providerID)
	case !choice.CanSignIn():
		return nil, fmt.Errorf("muxon can't sign in to %s in the browser, so it needs an API key", choice.Title)
	}
	attempt, err := signin.Start(ctx, choice.ID, choice.Title, *choice.Def.SignIn)
	if err != nil {
		return nil, fmt.Errorf("sign in to %s: %w", choice.Title, err)
	}
	return &SignIn{URL: attempt.URL, choice: choice, attempt: attempt}, nil
}

// Paste takes the address on which the browser ended, or the code that the provider
// shows. That helps when the browser runs on another computer.
func (s *SignIn) Paste(text string) error { return s.attempt.Paste(text) }

// Close stops waiting for the browser.
func (s *SignIn) Close() { s.attempt.Close() }

// Finish waits until the user signed in, saves that and returns what to tell the user.
func (s *SignIn) Finish(ctx context.Context) (string, error) {
	result, err := s.attempt.Wait(ctx)
	if err != nil {
		return "", err
	}
	said := "Signed in to " + s.choice.Title
	if s.choice.Def.SignIn.GivesKey() {
		if err := SaveKey(ctx, s.choice.ID, result.Key); err != nil {
			return "", err
		}
		return said + ", and saved the key that it gave muxon." + s.otherKey(), nil
	}
	if err := signin.Save(ctx, s.choice.ID, *s.choice.Def.SignIn, result.SignIn); err != nil {
		return "", err
	}
	if err := config.RememberProvider(s.choice.ID, s.choice.Def.BaseURL, s.choice.Def.APIKeyEnv); err != nil {
		return "", fmt.Errorf("save provider: %w", err)
	}
	if account := result.SignIn.Account; account != "" {
		said += " as " + account
	}
	return said + ".", nil
}

// otherKey warns when the saved key is not the one that muxon uses.
func (s *SignIn) otherKey() string {
	if _, from, _ := config.FindProviderKey(s.choice.Def.APIKeyEnv, s.choice.ID); from != config.KeyInEnv {
		return ""
	}
	return " muxon still uses the key in the environment variable " + s.choice.Def.APIKeyEnv + ", which comes first."
}

// SignOut ends the sign-in to a provider and returns what to tell the user. A saved key
// stays.
func SignOut(ctx context.Context, providerID string) (string, error) {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return "", err
	}
	choice, ok := findChoice(manifest, providerID)
	if !ok {
		return "", fmt.Errorf("unknown provider %q", providerID)
	}
	if !choice.CanSignIn() {
		return "", fmt.Errorf("muxon does not sign in to %s in the browser", choice.Title)
	}
	signedIn := choice.SignedIn()
	revokeErr, err := signin.Forget(ctx, providerID, *choice.Def.SignIn)
	if err != nil {
		return "", err
	}
	if !signedIn && revokeErr == nil {
		return "You were not signed in to " + choice.Title + ".", nil
	}
	if revokeErr != nil {
		slog.Warn("the provider did not end the sign-in", "provider", providerID, "err", revokeErr)
		return "Signed out of " + choice.Title + " on this computer only, because it could not be told. Remove muxon in your account there too.", nil
	}
	return "Signed out of " + choice.Title + ".", nil
}

// endSignIn signs out because a key takes over, or because the provider is removed.
func endSignIn(ctx context.Context, choice ProviderChoice) error {
	revokeErr, err := signin.Forget(ctx, choice.ID, *choice.Def.SignIn)
	if revokeErr != nil {
		slog.Warn("the provider did not end the sign-in", "provider", choice.ID, "err", revokeErr)
	}
	return err
}

// LogOut signs out of a provider and deletes its saved key. It returns what to tell the
// user, also when only a part of it worked.
func LogOut(ctx context.Context, providerID string) (string, error) {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return "", err
	}
	choice, ok := findChoice(manifest, providerID)
	if !ok {
		return "", fmt.Errorf("unknown provider %q", providerID)
	}
	var said []string
	if choice.CanSignIn() && !choice.Def.SignIn.GivesKey() {
		active, err := config.SignedIn(providerID)
		if active || err != nil {
			text, err := SignOut(ctx, providerID)
			if err != nil {
				return "", err
			}
			said = append(said, text)
		}
	}
	key, err := config.SavedProviderKey(providerID)
	if key != "" {
		if err := config.DeleteProviderKey(providerID); err != nil {
			return strings.Join(said, "\n"), fmt.Errorf("delete key: %w", err)
		}
		said = append(said, "Deleted the saved key of "+choice.Title+". It works until you delete it in your account there too.")
	}
	if len(said) == 0 && err == nil {
		said = append(said, "muxon has no sign-in and no saved key for "+choice.Title+".")
	}
	switch _, from, _ := config.FindProviderKey(choice.Def.APIKeyEnv, providerID); from {
	case config.KeyInEnv:
		said = append(said, "muxon still finds a key in the environment variable "+choice.Def.APIKeyEnv+".")
	case config.KeyInOpenCode:
		said = append(said, "muxon still finds the key that OpenCode has saved.")
	}
	return strings.Join(said, "\n"), err
}
