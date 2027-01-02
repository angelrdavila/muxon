package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/company"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/router"
	"github.com/angelrdavila/muxon/harness/internal/secret"
)

// DefaultServer is the provider id of a muxon-server that the user did not name.
const DefaultServer = "company"

// ErrNoServer is returned by [RefreshServer] for a server that the user did not log
// in to.
var ErrNoServer = errors.New("not connected to that muxon-server")

// ProviderInfo is a provider with what the user set for it.
type ProviderInfo struct {
	ProviderChoice
	// Shipped marks a provider that comes with muxon and can't be removed.
	Shipped bool
	// Defaults are the settings that muxon ships, and Own those that the user set
	// instead.
	Defaults, Own config.ProviderDef
	// KeyFrom is where muxon found the key, and KeyErr says which place it could not
	// read. KeySaved is set when the keyring has a key, even if another comes first.
	KeyFrom  config.KeySource
	KeySaved bool
	KeyErr   error
	// SignedIn is set when the user is signed in, which comes before a key. Account is
	// the name of the account, if it is known.
	SignedIn bool
	Account  string
	// Added is what the user added to a provider that runs model files.
	Added []AddedEntry
}

// Ready reports whether the provider can be connected without asking for a key or a model.
// Unlike [ProviderChoice.Ready], it uses what [LoadSettings] found and reads no key.
func (p ProviderInfo) Ready() bool {
	if p.RunsFiles() {
		return len(p.Added) > 0
	}
	return p.Local || p.SignedIn || p.KeyFrom != config.KeyNotFound
}

// Settings are the providers and models of muxon and of the user's catalog.json.
type Settings struct {
	// Path is the catalog.json that holds what the user set.
	Path string
	// Providers are those of [ProviderChoices], in the same order.
	Providers []ProviderInfo
	Models    []config.ModelDef
	// Worker and Escalated are the model ids that the user chose for all providers.
	Worker, Escalated string
	// Next is the provider that a new session starts with, or "" when none is ready.
	Next string
	// AlwaysWorktree is what [StartsInWorktree] follows.
	AlwaysWorktree bool
	// Secrets are those of the user for the model, without their values.
	Secrets []secret.Secret
}

// LoadSettings reads the settings. When catalog.json or config.toml can't be read, it returns
// what muxon ships together with the error.
func LoadSettings() (Settings, error) {
	shipped, err := config.LoadEmbeddedManifest()
	if err != nil {
		return Settings{}, err
	}
	path, err := config.CatalogPath()
	if err != nil {
		return Settings{}, err
	}
	catalog, catalogErr := config.LoadCatalog()
	manifest := config.Merge(shipped, catalog)
	user, userErr := config.LoadUserConfig()
	if userErr != nil {
		userErr = fmt.Errorf("read config.toml: %w", userErr)
	}
	var addedErr error
	settings := Settings{
		Path: path, Models: manifest.Models, Worker: catalog.Worker, Escalated: catalog.Escalated, AlwaysWorktree: user.Worktree.Always,
	}
	for _, choice := range providerChoices(manifest) {
		info := ProviderInfo{ProviderChoice: choice}
		info.Defaults, info.Shipped = shipped.Providers[choice.ID]
		info.Own = changed(catalog.Providers[choice.ID], info.Defaults)
		if choice.Local {
			info.Shipped = info.Shipped || choice.ID == router.OllamaProvider
			info.Def = router.LocalDef(choice.ID, choice.Def)
			if choice.RunsFiles() && catalogErr == nil {
				added, err := AddedTo(choice.ID)
				info.Added, addedErr = added, errors.Join(addedErr, err)
			}
		} else {
			info.findKey()
		}
		settings.Providers = append(settings.Providers, info)
	}
	var secretsErr error
	settings.Secrets, secretsErr = Secrets()
	start, err := StartConnection(manifest)
	if start.Provider != nil || start.Reconnect != "" {
		settings.Next = cmp.Or(start.Reconnect, start.ProviderID)
	}
	return settings, errors.Join(catalogErr, userErr, addedErr, secretsErr, err)
}

func (p *ProviderInfo) findKey() {
	_, p.KeyFrom, p.KeyErr = config.FindProviderKey(p.Def.APIKeyEnv, p.ID)
	p.KeySaved = p.KeyFrom == config.KeyInKeyring
	if p.KeyFrom == config.KeyInEnv {
		saved, err := config.SavedProviderKey(p.ID)
		p.KeySaved, p.KeyErr = saved != "", err
	}
	if !p.CanSignIn() || p.Def.SignIn.GivesKey() {
		return
	}
	saved, err := config.LoadSignIn(p.ID)
	p.SignedIn, p.Account = saved.Active(), saved.Account
	p.KeyErr = cmp.Or(p.KeyErr, err)
}

// changed returns entry without the values that are the same in shipped. Connecting a
// provider writes those to the catalog too.
func changed(entry, shipped config.ProviderDef) config.ProviderDef {
	drop := func(value *string, same string) {
		if *value == same {
			*value = ""
		}
	}
	drop(&entry.API, shipped.API)
	drop(&entry.BaseURL, shipped.BaseURL)
	drop(&entry.APIKeyEnv, shipped.APIKeyEnv)
	drop(&entry.Title, shipped.Title)
	drop(&entry.Logo, shipped.Logo)
	drop(&entry.DefaultModel, shipped.DefaultModel)
	drop(&entry.EscalatedModel, shipped.EscalatedModel)
	drop(&entry.SessionHeader, shipped.SessionHeader)
	drop(&entry.ResponsesURL, shipped.ResponsesURL)
	drop(&entry.FreeNote, shipped.FreeNote)
	if entry.Order == shipped.Order {
		entry.Order = 0
	}
	return entry
}

// AddProvider adds a provider that muxon does not have yet.
func AddProvider(id string, def config.ProviderDef) error {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return err
	}
	for _, choice := range providerChoices(manifest) {
		if choice.ID == id {
			return fmt.Errorf("muxon already has a provider with the id %q", id)
		}
	}
	return config.SaveProvider(id, def)
}

// RemoveProvider forgets a provider that the user added, its models, its saved key and its
// sign-in.
func RemoveProvider(ctx context.Context, id string) error {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return err
	}
	choice, known := findChoice(manifest, id)
	if err := config.RemoveProvider(id); err != nil {
		return err
	}
	if known && choice.SignedIn() {
		if err := endSignIn(ctx, choice); err != nil {
			return err
		}
	}
	return forgetProvider(id)
}

func forgetProvider(id string) error {
	if err := config.DeleteProviderKey(id); err != nil {
		return fmt.Errorf("delete key: %w", err)
	}
	if err := config.DeleteSignIn(id); err != nil {
		return err
	}
	if config.LastProvider() == id {
		return config.SaveLastProvider("")
	}
	return nil
}

// SaveKey saves the key of a provider in the keyring, without checking it. It replaces a
// sign-in.
func SaveKey(ctx context.Context, providerID, key string) error {
	if err := config.StoreProviderKey(providerID, key); err != nil {
		return withoutKey(fmt.Errorf("save key: %w", err), key)
	}
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return err
	}
	if choice, ok := findChoice(manifest, providerID); ok && choice.SignedIn() {
		if err := endSignIn(ctx, choice); err != nil {
			return err
		}
	}
	def := manifest.Providers[providerID]
	return config.RememberProvider(providerID, def.BaseURL, def.APIKeyEnv)
}

// ConnectServer logs in to the muxon-server at base, which [company.BaseURL] returns,
// and makes it the provider of later sessions. It returns the server's models, the
// default one first.
func ConnectServer(ctx context.Context, name, base, key string) ([]config.ModelDef, error) {
	models, err := company.NewClient(base, key).Models(ctx, name)
	if err != nil {
		return nil, withoutKey(fmt.Errorf("connect: %w", err), key)
	}
	if err := config.SaveCompany(name, base, models); err != nil {
		return nil, err
	}
	if err := config.StoreProviderKey(name, key); err != nil {
		return nil, withoutKey(fmt.Errorf("save key: %w", err), key)
	}
	if err := config.SaveLastProvider(name); err != nil {
		return nil, err
	}
	return models, config.SaveLastModel(models[0].Model)
}

// RefreshServer reads the models again from a muxon-server that the user logged in
// to, and returns its address and models.
func RefreshServer(ctx context.Context, name string) (string, []config.ModelDef, error) {
	catalog, err := config.LoadCatalog()
	if err != nil {
		return "", nil, err
	}
	server := catalog.Providers[name]
	if !server.MuxonServer {
		return "", nil, ErrNoServer
	}
	key, err := config.ResolveProviderKey(server.APIKeyEnv, name)
	if err != nil {
		return "", nil, err
	}
	models, err := ConnectServer(ctx, name, server.BaseURL, key)
	return server.BaseURL, models, err
}

// DisconnectServer forgets a muxon-server and its key.
func DisconnectServer(name string) error {
	if err := config.RemoveCompany(name); err != nil {
		return err
	}
	return forgetProvider(name)
}

// secretLength is the length from which a key counts as a secret. Shorter ones are
// made up, for servers that ask for none.
const secretLength = 8

// withoutKey removes key from the text of err, because some servers repeat the key
// that they refuse.
func withoutKey(err error, key string) error {
	if err == nil || len(key) < secretLength || !strings.Contains(err.Error(), key) {
		return err
	}
	return errors.New(strings.ReplaceAll(err.Error(), key, "[key]"))
}
