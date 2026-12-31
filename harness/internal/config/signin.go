package config

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/zalando/go-keyring"
)

// The ways to sign in to a provider in the browser. See [SignInDef].
const (
	// SignInOAuth is OAuth 2.0 with an authorization code and PKCE. It is the default.
	SignInOAuth = "oauth"
	// SignInOAuthAgent is [SignInOAuth] for a server that gives each installation its
	// own client id at the first sign-in.
	SignInOAuthAgent = "oauth_agent"
	// SignInKey ends with an API key, which muxon then keeps like a pasted one.
	SignInKey = "key"
)

// SignInFlows are the values of [SignInDef].Flow, the default first.
var SignInFlows = []string{SignInOAuth, SignInOAuthAgent, SignInKey}

// SignInDef says how a user can sign in to a provider in the browser instead of
// pasting a key.
type SignInDef struct {
	// Label is the text of the button, such as "Sign in with Example".
	Label string `yaml:"label" json:"label,omitempty"`
	// Flow is one of [SignInFlows]. Empty means the first.
	Flow string `yaml:"flow" json:"flow,omitempty"`
	// Issuer is the address of the OAuth server. Its published description fills in the
	// addresses below that are empty.
	Issuer       string `yaml:"issuer" json:"issuer,omitempty"`
	AuthorizeURL string `yaml:"authorize_url" json:"authorize_url,omitempty"`
	TokenURL     string `yaml:"token_url" json:"token_url,omitempty"`
	RevokeURL    string `yaml:"revoke_url" json:"revoke_url,omitempty"`
	// ClientID names muxon to the server.
	ClientID string   `yaml:"client_id" json:"client_id,omitempty"`
	Scopes   []string `yaml:"scopes" json:"scopes,omitempty"`
	// RequiredScope is the one of Scopes without which the sign-in is of no use, because
	// a user can leave some out.
	RequiredScope string `yaml:"required_scope" json:"required_scope,omitempty"`
	// Resource is the API that the token is for (RFC 8707).
	Resource string `yaml:"resource" json:"resource,omitempty"`
	// Params are further parameters of the page where the user signs in.
	Params map[string]string `yaml:"params" json:"params,omitempty"`
	// Redirect is the address on this computer to which the browser returns. If its port
	// is taken or left out, muxon uses a free one.
	Redirect string `yaml:"redirect" json:"redirect,omitempty"`

	// API and BaseURL replace those of the provider for requests with a sign-in.
	API     string `yaml:"api" json:"api,omitempty"`
	BaseURL string `yaml:"base_url" json:"base_url,omitempty"`
	// StreamOnly and NoOutputLimit are for openai_responses: the server takes only
	// streamed requests, and none with a limit for the output.
	StreamOnly    bool `yaml:"stream_only" json:"stream_only,omitempty"`
	NoOutputLimit bool `yaml:"no_output_limit" json:"no_output_limit,omitempty"`
	// Plan means that the user's plan pays for the requests, not a price per token.
	Plan bool `yaml:"plan" json:"plan,omitempty"`
}

// GivesKey reports whether the sign-in ends with an API key.
func (d SignInDef) GivesKey() bool { return d.Flow == SignInKey }

func checkSignIn(d *SignInDef) error {
	if d == nil {
		return nil
	}
	if d.Flow != "" && !slices.Contains(SignInFlows, d.Flow) {
		return fmt.Errorf("unknown sign-in flow %q; muxon knows %s", d.Flow, strings.Join(SignInFlows, ", "))
	}
	if d.API != "" && !slices.Contains(ProviderAPIs, d.API) {
		return fmt.Errorf("unknown api %q for the sign-in; muxon speaks %s", d.API, strings.Join(ProviderAPIs, ", "))
	}
	if d.Issuer == "" && (d.AuthorizeURL == "" || d.TokenURL == "") {
		return errors.New("a sign-in needs an issuer, or an authorize_url and a token_url")
	}
	if !d.GivesKey() && d.ClientID == "" {
		return errors.New("a sign-in needs a client_id")
	}
	for _, address := range []string{d.Issuer, d.AuthorizeURL, d.TokenURL, d.RevokeURL, d.BaseURL} {
		if err := CheckPrivate(address); err != nil {
			return err
		}
	}
	return nil
}

// Check returns an error if a sign-in can't work as d describes it.
func (d SignInDef) Check() error { return checkSignIn(&d) }

// CheckPrivate returns an error if others on the network could read what is sent to
// address. It accepts an empty address.
func CheckPrivate(address string) error {
	if err := checkAddress(address); err != nil || address == "" {
		return err
	}
	u, err := url.Parse(address)
	if err != nil {
		return errors.New("an address must look like https://api.example.com/v1")
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); u.Scheme == "https" || host == "localhost" || ip != nil && ip.IsLoopback() {
		return nil
	}
	return errors.New("a sign-in needs addresses with https")
}

// SignIn is what muxon keeps of a sign-in.
type SignIn struct {
	// ClientID is the id with which the user signed in.
	ClientID string `json:"client_id,omitempty"`
	// Account is the name of the user's account, if the server tells it.
	Account string    `json:"account,omitempty"`
	Access  string    `json:"access,omitempty"`
	Refresh string    `json:"refresh,omitempty"`
	Expires time.Time `json:"expires,omitzero"`
}

// Active reports whether the sign-in still has something to send.
func (s SignIn) Active() bool { return s.Access != "" || s.Refresh != "" }

// The Windows keyring takes at most 2560 bytes per entry, and a sign-in is often longer.
// So it is saved in parts, and a first entry names them.
const signInPart = 2000

// signInHead is the first entry of a saved sign-in. Generation is new at each save, so
// that a reader never mixes the parts of two.
type signInHead struct {
	Generation string `json:"generation"`
	Parts      int    `json:"parts"`
	Active     bool   `json:"active"`
}

// A provider id has no slash, so these never meet the entry of a key.
func signInEntry(providerID string) string { return providerID + "/sign-in" }

func signInPartEntry(providerID, generation string, part int) string {
	return fmt.Sprintf("%s/%s/%d", signInEntry(providerID), generation, part)
}

func readSignInHead(providerID string) (signInHead, error) {
	var head signInHead
	text, err := secrets.Get(keyringService, signInEntry(providerID))
	if errors.Is(err, keyring.ErrNotFound) {
		return head, nil
	}
	if err != nil {
		return head, fmt.Errorf("read the keyring: %w", err)
	}
	if err := json.Unmarshal([]byte(text), &head); err != nil {
		return head, errors.New("the saved sign-in can't be read; sign in again")
	}
	return head, nil
}

// SignedIn reports whether the user is signed in to a provider.
func SignedIn(providerID string) (bool, error) {
	if providerID == "" {
		return false, nil
	}
	head, err := readSignInHead(providerID)
	return head.Active, err
}

// LoadSignIn returns the saved sign-in of a provider, or a zero one.
func LoadSignIn(providerID string) (SignIn, error) {
	const tries = 3
	var err error
	for range tries {
		var head signInHead
		if head, err = readSignInHead(providerID); err != nil || head.Parts == 0 {
			return SignIn{}, err
		}
		var text strings.Builder
		for part := range head.Parts {
			var piece string
			if piece, err = secrets.Get(keyringService, signInPartEntry(providerID, head.Generation, part)); err != nil {
				break
			}
			text.WriteString(piece)
		}
		if err != nil {
			continue
		}
		var saved SignIn
		if json.Unmarshal([]byte(text.String()), &saved) != nil {
			return SignIn{}, errors.New("the saved sign-in can't be read; sign in again")
		}
		return saved, nil
	}
	return SignIn{}, fmt.Errorf("read the sign-in from the keyring: %w", err)
}

// SaveSignIn replaces the saved sign-in of a provider.
func SaveSignIn(providerID string, s SignIn) error {
	if providerID == "" {
		return errors.New("provider id required")
	}
	text, err := json.Marshal(s)
	if err != nil {
		return err
	}
	old, headErr := readSignInHead(providerID)
	id := make([]byte, 8)
	if _, err := rand.Read(id); err != nil {
		return err
	}
	head := signInHead{Generation: hex.EncodeToString(id), Active: s.Active()}
	for piece := range slices.Chunk(text, signInPart) {
		if err := secrets.Set(keyringService, signInPartEntry(providerID, head.Generation, head.Parts), string(piece)); err != nil {
			return errors.Join(fmt.Errorf("save the sign-in in the keyring: %w", err), deleteSignInParts(providerID, head))
		}
		head.Parts++
	}
	first, err := json.Marshal(head)
	if err != nil {
		return err
	}
	if err := secrets.Set(keyringService, signInEntry(providerID), string(first)); err != nil {
		return errors.Join(fmt.Errorf("save the sign-in in the keyring: %w", err), deleteSignInParts(providerID, head))
	}
	if headErr != nil {
		return nil
	}
	return deleteSignInParts(providerID, old)
}

// DeleteSignIn removes the saved sign-in of a provider, if there is one.
func DeleteSignIn(providerID string) error {
	head, headErr := readSignInHead(providerID)
	if err := secrets.Delete(keyringService, signInEntry(providerID)); err != nil {
		return fmt.Errorf("delete the sign-in from the keyring: %w", err)
	}
	if headErr != nil {
		return nil
	}
	return deleteSignInParts(providerID, head)
}

func deleteSignInParts(providerID string, head signInHead) error {
	var failed error
	for part := range head.Parts {
		failed = errors.Join(failed, secrets.Delete(keyringService, signInPartEntry(providerID, head.Generation, part)))
	}
	if failed != nil {
		return fmt.Errorf("delete an old sign-in from the keyring: %w", failed)
	}
	return nil
}

// SetPlan says whether the user's plan with a provider pays for the requests to it. Its
// models then have no price per token.
func (m *Manifest) SetPlan(providerID string, pays bool) {
	def, ok := m.Providers[providerID]
	if !ok {
		return
	}
	def.PlanPays = pays
	m.Providers[providerID] = def
	for i := range m.Models {
		if m.Models[i].Provider == providerID {
			m.Models[i].PlanPays = pays
		}
	}
}

// MarkPlans calls [Manifest.SetPlan] for each provider with a plan. A keyring that can't
// be read counts as no sign-in here; the request then says so.
func (m *Manifest) MarkPlans() {
	for id, def := range m.Providers {
		if def.SignIn == nil || !def.SignIn.Plan {
			continue
		}
		signedIn, err := SignedIn(id)
		m.SetPlan(id, err == nil && signedIn)
	}
}

// KeysOnly makes m use the API keys of all providers, even where the user is signed in.
func (m *Manifest) KeysOnly() {
	for id, def := range m.Providers {
		if def.SignIn == nil {
			continue
		}
		m.SetPlan(id, false)
		def.SignIn, def.PlanPays = nil, false
		m.Providers[id] = def
	}
}
