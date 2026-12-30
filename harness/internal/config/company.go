package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// SaveCompany records a muxon-server and its models in the user catalog, and
// makes its first model the default worker. It never stores a key.
func SaveCompany(id, baseURL string, models []ModelDef) error {
	if len(models) == 0 {
		return errors.New("the server allows no models")
	}
	base, err := LoadEmbeddedManifest()
	if err != nil {
		return err
	}
	if _, taken := base.Providers[id]; taken || id == "" {
		return fmt.Errorf("%q can't be used as a name, because muxon has a provider with it", id)
	}
	return editCatalog(func(cat *Catalog) error {
		if old, ok := cat.Providers[id]; ok && !old.MuxonServer {
			return fmt.Errorf("the catalog already has a provider named %q", id)
		}
		if cat.Providers == nil {
			cat.Providers = map[string]ProviderDef{}
		}
		cat.Providers[id] = ProviderDef{API: "openai_chat", BaseURL: baseURL, MuxonServer: true}
		cat.Models = append(withoutProvider(cat.Models, id), models...)
		cat.Worker = models[0].ID
		return nil
	})
}

// RemoveCompany forgets a muxon-server. muxon's own defaults apply again.
func RemoveCompany(id string) error {
	return editCatalog(func(cat *Catalog) error {
		if !cat.Providers[id].MuxonServer {
			return fmt.Errorf("not connected to a muxon-server named %q", id)
		}
		cat.forget(id)
		return nil
	})
}

// forget removes a provider, its models and the roles that name one of them.
func (c *Catalog) forget(id string) {
	delete(c.Providers, id)
	for _, role := range []*string{&c.Worker, &c.Escalated} {
		if slices.ContainsFunc(c.Models, func(m ModelDef) bool { return m.Provider == id && m.ID == *role }) {
			*role = ""
		}
	}
	c.Models = withoutProvider(c.Models, id)
}

func withoutProvider(models []ModelDef, id string) []ModelDef {
	return slices.DeleteFunc(models, func(m ModelDef) bool { return m.Provider == id })
}

// catalogFile keeps two edits in this process from losing each other's changes, and
// keeps a reader from seeing a file that is half written.
var catalogFile sync.RWMutex

func editCatalog(edit func(*Catalog) error) error {
	catalogFile.Lock()
	defer catalogFile.Unlock()
	path, err := CatalogPath()
	if err != nil {
		return err
	}
	cat, err := readCatalog()
	if err != nil {
		return err
	}
	if err := edit(&cat); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cat, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}
