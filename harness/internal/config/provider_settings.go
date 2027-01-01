package config

import (
	"errors"
	"fmt"
	"net/url"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

var envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// SaveProvider makes own the user's entry for a provider in the catalog. A field that
// own leaves empty keeps the value that muxon ships. The models that own names and
// muxon does not know yet must be in models.
func SaveProvider(id string, own ProviderDef, models ...ModelDef) error {
	base, err := LoadEmbeddedManifest()
	if err != nil {
		return err
	}
	_, shipped := base.Providers[id]
	own.BaseURL = strings.TrimRight(strings.TrimSpace(own.BaseURL), "/")
	if err := checkProvider(id, own, shipped); err != nil {
		return err
	}
	return editCatalog(func(cat *Catalog) error {
		if cat.Providers == nil {
			cat.Providers = map[string]ProviderDef{}
		}
		cat.Providers[id] = own
		cat.addModels(base, models)
		cat.addListed(base, own.DefaultModel, own.EscalatedModel)
		merged := MergeCatalog(base, *cat)
		for _, model := range []string{own.DefaultModel, own.EscalatedModel} {
			if err := checkModel(merged, model); err != nil {
				return err
			}
		}
		if md, err := merged.ResolveModel(own.DefaultModel); err == nil && md.Provider != id {
			return fmt.Errorf("%s belongs to %s, so new connections to %s can't start with it", md.ID, md.Provider, id)
		}
		return nil
	})
}

// RemoveProvider deletes a provider that the user added, and its models. A provider
// that muxon ships stays; see [ResetProvider].
func RemoveProvider(id string) error {
	base, err := LoadEmbeddedManifest()
	if err != nil {
		return err
	}
	if _, shipped := base.Providers[id]; shipped {
		return fmt.Errorf("%s comes with muxon, so it can't be removed", id)
	}
	return editCatalog(func(cat *Catalog) error {
		if _, ok := cat.Providers[id]; !ok {
			return fmt.Errorf("the catalog has no provider named %q", id)
		}
		cat.forget(id)
		return nil
	})
}

// ResetProvider deletes what the user set for a provider that muxon ships.
func ResetProvider(id string) error {
	return editCatalog(func(cat *Catalog) error {
		delete(cat.Providers, id)
		return nil
	})
}

// ChangeProvider lets change edit the user's entry for a provider that muxon knows. An entry
// that is empty then goes away.
func ChangeProvider(id string, change func(own *ProviderDef)) error {
	return editCatalog(func(cat *Catalog) error {
		own := cat.Providers[id]
		change(&own)
		if err := checkAddress(own.BaseURL); err != nil {
			return err
		}
		if len(own.ModelPaths) == 0 {
			own.ModelPaths = nil
		}
		if reflect.DeepEqual(own, ProviderDef{}) {
			delete(cat.Providers, id)
			return nil
		}
		if cat.Providers == nil {
			cat.Providers = map[string]ProviderDef{}
		}
		cat.Providers[id] = own
		return nil
	})
}

// SaveRoles sets the models that the catalog uses for every provider: the worker that
// new sessions start with, and the escalated one that takes over from it. An empty id
// leaves the choice to muxon. Models that muxon does not know yet, not even from the list of
// a provider, must be in models.
func SaveRoles(worker, escalated string, models ...ModelDef) error {
	base, err := LoadEmbeddedManifest()
	if err != nil {
		return err
	}
	return editCatalog(func(cat *Catalog) error {
		cat.addModels(base, models)
		cat.addListed(base, worker, escalated)
		merged := MergeCatalog(base, *cat)
		if err := errors.Join(checkModel(merged, worker), checkModel(merged, escalated)); err != nil {
			return err
		}
		cat.Worker, cat.Escalated = worker, escalated
		return nil
	})
}

func (c *Catalog) addModels(base *Manifest, models []ModelDef) {
	for _, model := range models {
		if _, err := MergeCatalog(base, *c).ResolveModel(model.ID); err != nil {
			c.Models = append(c.Models, model)
		}
	}
}

// addListed adds the models with those ids that muxon knows only from the list of a
// provider. It saves nothing else about them, so that they follow the list.
func (c *Catalog) addListed(base *Manifest, ids ...string) {
	merged := MergeCatalog(base, *c)
	merged.addListings(base, *c)
	for _, id := range ids {
		if md, err := merged.ResolveModel(id); err == nil && md.Listed {
			c.addModels(base, []ModelDef{{ID: md.ID, Provider: md.Provider, Model: md.Model}})
		}
	}
}

func checkModel(m *Manifest, id string) error {
	if id == "" {
		return nil
	}
	md, err := m.ResolveModel(id)
	if err != nil {
		return err
	}
	_, err = m.ProviderForModel(md)
	return err
}

func checkProvider(id string, own ProviderDef, shipped bool) error {
	switch {
	case id == "":
		return errors.New("the provider needs an id")
	case strings.ContainsFunc(id, func(r rune) bool { return r == '/' || unicode.IsSpace(r) || unicode.IsControl(r) }):
		return errors.New("the id must not contain spaces or slashes")
	case own.BaseURL == "" && !shipped && own.API != LlamaCppAPI:
		return errors.New("the provider needs an address")
	case own.API != "" && !slices.Contains(ProviderAPIs, own.API):
		return fmt.Errorf("unknown api %q; muxon speaks %s", own.API, strings.Join(ProviderAPIs, ", "))
	case own.APIKeyEnv != "" && !envName.MatchString(own.APIKeyEnv):
		return errors.New("the environment variable must be a name such as MY_API_KEY, not the key")
	}
	return errors.Join(checkAddress(own.BaseURL), checkAddress(own.ResponsesURL), checkSignIn(own.SignIn))
}

// checkAddress never repeats the address, because a login in it is a secret.
func checkAddress(address string) error {
	if address == "" {
		return nil
	}
	u, err := url.Parse(address)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("an address must look like https://api.example.com/v1")
	}
	if u.User != nil {
		return errors.New("an address must not contain a login")
	}
	return nil
}
