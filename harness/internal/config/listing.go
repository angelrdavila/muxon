package config

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// MaxStatedWindow bounds the context window that muxon takes from a server or a list by
// itself. Every call sends the conversation again, so a window of a million tokens makes a
// long session slow and expensive. A profile can set more.
const MaxStatedWindow = 131072

// Listing is the list of models that muxon keeps for a provider, so that it knows them and
// their prices at the next start.
type Listing struct {
	// Address is the base URL of the provider at that time. A list for another address says
	// nothing.
	Address string    `json:"address"`
	Read    time.Time `json:"read"`
	// Public is set when the models come from the public catalog, because there was no key to
	// ask the provider with.
	Public bool `json:"public,omitempty"`
	// Account tells the keys and sign-ins apart that the list was read with, because each can
	// see other models. SignIn is set for a sign-in.
	Account string               `json:"account,omitempty"`
	SignIn  bool                 `json:"sign_in,omitempty"`
	Models  []provider.ModelInfo `json:"models"`
}

// SaveListing keeps the list of a provider for later sessions.
func SaveListing(providerID string, listing Listing) error {
	return SaveModelFile(providerID, listing)
}

// DropListing forgets the list of a provider.
func DropListing(providerID string) error {
	path, err := modelFile(providerID)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// keptListings has the lists that were read from a file, because muxon needs them often.
var keptListings struct {
	sync.Mutex
	byPath map[string]keptListing
}

type keptListing struct {
	written time.Time
	size    int64
	Listing
}

// LoadListing returns the list that muxon kept for a provider. It is empty if there is none
// for address. The caller must not change its models.
func LoadListing(providerID, address string) (Listing, error) {
	listing, err := readListing(providerID)
	if err != nil {
		return Listing{}, err
	}
	if listing.Address != address {
		return Listing{}, nil
	}
	return listing, nil
}

func readListing(providerID string) (Listing, error) {
	path, err := modelFile(providerID)
	if err != nil {
		return Listing{}, err
	}
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Listing{}, nil
	}
	if err != nil {
		return Listing{}, err
	}
	keptListings.Lock()
	defer keptListings.Unlock()
	if kept, ok := keptListings.byPath[path]; ok && kept.written.Equal(info.ModTime()) && kept.size == info.Size() {
		return kept.Listing, nil
	}
	var listing Listing
	if err := LoadModelFile(providerID, &listing); err != nil {
		return Listing{}, err
	}
	if keptListings.byPath == nil {
		keptListings.byPath = map[string]keptListing{}
	}
	keptListings.byPath[path] = keptListing{written: info.ModTime(), size: info.Size(), Listing: listing}
	return listing, nil
}

// SaveModelFile writes value as JSON to a file in the folder for lists of models. Another
// process never sees half of it.
func SaveModelFile(name string, value any) error {
	path, err := modelFile(name)
	if err != nil {
		return err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), "new-*")
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	if err = errors.Join(err, file.Close()); err == nil {
		err = replaceFile(file.Name(), path)
	}
	if err != nil {
		_ = os.Remove(file.Name())
		return fmt.Errorf("keep the models of %s: %w", name, err)
	}
	return nil
}

// replaceFile renames a file to path. Windows refuses that while somebody reads the old file,
// which takes only a moment.
func replaceFile(name, path string) error {
	modelFiles.Lock()
	defer modelFiles.Unlock()
	var err error
	for range 20 {
		if err = os.Rename(name, path); err == nil || !errors.Is(err, fs.ErrPermission) {
			return err
		}
		time.Sleep(25 * time.Millisecond)
	}
	return err
}

// modelFiles keeps this process from reading a file while it replaces one.
var modelFiles sync.RWMutex

// LoadModelFile reads what [SaveModelFile] wrote into value. A missing file changes nothing.
func LoadModelFile(name string, value any) error {
	path, err := modelFile(name)
	if err != nil {
		return err
	}
	modelFiles.RLock()
	data, err := os.ReadFile(path)
	modelFiles.RUnlock()
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	return nil
}

func modelFile(name string) (string, error) {
	home, err := MuxonHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "models", url.QueryEscape(name)+".json"), nil
}

// addListings adds what the kept lists say about the models of every provider. What the
// user set in cat comes first.
func (m *Manifest) addListings(base *Manifest, cat Catalog) {
	for _, id := range m.ProviderIDs() {
		listing, err := LoadListing(id, m.Providers[id].BaseURL)
		if err != nil {
			slog.Warn("the kept list of models is not used", "provider", id, "err", err)
			continue
		}
		if signedIn, _ := SignedIn(id); signedIn != listing.SignIn {
			listing.Public = true
		}
		m.addListing(id, listing, base, cat)
	}
}

// AddListing adds what a list says about the models of a provider, as [Merge] does. m must
// not be in use.
func (m *Manifest) AddListing(providerID string, listing Listing) error {
	base, err := LoadEmbeddedManifest()
	if err != nil {
		return err
	}
	cat, err := LoadCatalog()
	if err != nil {
		return err
	}
	m.addListing(providerID, listing, base, cat)
	return nil
}

func (m *Manifest) addListing(providerID string, listing Listing, base *Manifest, cat Catalog) {
	if len(listing.Models) == 0 {
		return
	}
	models := listing.Models
	if own := cat.Providers[providerID].API; own != "" && own != base.Providers[providerID].API {
		models = withoutAPI(models)
	}
	m.addListed(providerID, models, cat.Models)
	if listing.Public {
		return
	}
	for i := range m.Models {
		md := &m.Models[i]
		if md.Provider != providerID {
			continue
		}
		shipped := slices.ContainsFunc(base.Models, func(b ModelDef) bool { return b.ID == md.ID && b.Model == md.Model && b.Provider == providerID })
		listed := slices.ContainsFunc(models, func(info provider.ModelInfo) bool { return info.ID == md.Model })
		md.Gone = shipped && !listed && !cat.names(md.ID)
	}
}

// names reports whether the user wrote something about the model with that id. Then the
// provider may take it although its list does not have it, for example under another name.
func (c Catalog) names(id string) bool {
	if id == c.Worker || id == c.Escalated || slices.ContainsFunc(c.Models, func(md ModelDef) bool { return md.ID == id }) {
		return true
	}
	for _, p := range c.Providers {
		if id == p.DefaultModel || id == p.EscalatedModel {
			return true
		}
	}
	return false
}

func withoutAPI(models []provider.ModelInfo) []provider.ModelInfo {
	out := slices.Clone(models)
	for i := range out {
		out[i].API, out[i].BaseURL = "", ""
	}
	return out
}

// addListed adds the models of a list of a provider that can chat. For a model that m has
// already, it takes over the price and the API, unless own, the models in the catalog of the
// user, set them.
func (m *Manifest) addListed(providerID string, models []provider.ModelInfo, own []ModelDef) {
	def := m.Providers[providerID]
	known, ids := map[string][]int{}, map[string]bool{}
	for i, md := range m.Models {
		ids[md.ID] = true
		if md.Provider == providerID {
			known[md.Model] = append(known[md.Model], i)
		}
	}
	for _, info := range models {
		if info.NonChat() || info.ID == "" {
			continue
		}
		listed := ModelDef{ID: providerID + "/" + info.ID, Provider: providerID, Model: info.ID, Listed: true, PlanPays: def.PlanPays}
		listed.setPrice(info.Price, def.FreeNote)
		if usableAddress(def.BaseURL, info.BaseURL) {
			listed.API, listed.BaseURL = info.API, info.BaseURL
		}
		listed.Capabilities = listedCapabilities(info)
		at, ok := known[info.ID]
		if !ok {
			ApplyDefaults(&listed.Capabilities)
			for ids[listed.ID] {
				listed.ID += "-listed"
			}
			ids[listed.ID] = true
			known[info.ID] = []int{len(m.Models)}
			m.Models = append(m.Models, listed)
			continue
		}
		for _, i := range at {
			m.Models[i].takeOver(listed, info.Price != nil, own)
		}
	}
}

// takeOver updates d, a model with a profile or from an older list. Of the capabilities it
// takes only those that the profile leaves open.
func (d *ModelDef) takeOver(listed ModelDef, priced bool, own []ModelDef) {
	if d.Listed {
		listed.ID, listed.PlanPays = d.ID, d.PlanPays
		ApplyDefaults(&listed.Capabilities)
		if !priced {
			listed.InputPerM, listed.OutputPerM, listed.CachedInputPerM, listed.CacheWritePerM = d.InputPerM, d.OutputPerM, d.CachedInputPerM, d.CacheWritePerM
			listed.Free, listed.PriceNote = d.Free, d.PriceNote
		}
		*d = listed
		return
	}
	caps := &d.Capabilities
	if caps.WindowAssumed && listed.Capabilities.ContextWindow > 0 {
		caps.ContextWindow, caps.WindowAssumed = listed.Capabilities.ContextWindow, false
	}
	if caps.ProtocolAssumed && listed.Capabilities.ToolProtocol != "" {
		caps.ToolProtocol, caps.ProtocolAssumed = listed.Capabilities.ToolProtocol, false
	}
	caps.Vision = cmp.Or(caps.Vision, listed.Capabilities.Vision)
	var set ModelDef
	if i := slices.IndexFunc(own, func(md ModelDef) bool { return md.ID == d.ID }); i >= 0 {
		set = own[i]
	}
	if priced && !set.Free && set.InputPerM == 0 && set.OutputPerM == 0 {
		d.InputPerM, d.OutputPerM, d.Free, d.PriceNote = listed.InputPerM, listed.OutputPerM, listed.Free, listed.PriceNote
		if set.CachedInputPerM == 0 {
			d.CachedInputPerM = listed.CachedInputPerM
		}
		if set.CacheWritePerM == 0 {
			d.CacheWritePerM = listed.CacheWritePerM
		}
	}
	if listed.API != "" && set.API == "" && set.BaseURL == "" {
		d.API, d.BaseURL = listed.API, listed.BaseURL
	}
}

func (d *ModelDef) setPrice(price *provider.Price, freeNote string) {
	if price == nil {
		return
	}
	d.InputPerM, d.OutputPerM = price.Input, price.Output
	d.CachedInputPerM, d.CacheWritePerM = price.CacheRead, price.CacheWrite
	if d.Free = price.Free(); d.Free {
		d.PriceNote = freeNote
	}
}

// listedCapabilities returns what a list says about a model. The window ends where a larger
// prompt would cost more.
func listedCapabilities(info provider.ModelInfo) Capabilities {
	var caps Capabilities
	if info.Window.Usable > 0 {
		caps.ContextWindow = min(info.Window.Usable, MaxStatedWindow)
		if info.Price != nil && info.Price.UpTo > 0 {
			caps.ContextWindow = min(caps.ContextWindow, info.Price.UpTo)
		}
	}
	if info.Vision {
		caps.Vision = &info.Vision
	}
	if info.Tools != nil {
		caps.ToolProtocol = "two_step"
		if *info.Tools {
			caps.ToolProtocol = "native"
		}
	}
	return caps
}

// usableAddress reports whether muxon may send the key of a provider to an address from a
// list: it has to be on the same server as the provider itself.
func usableAddress(own, listed string) bool {
	if listed == "" {
		return true
	}
	a, errA := url.Parse(own)
	b, errB := url.Parse(listed)
	return errA == nil && errB == nil && b.User == nil && a.Host != "" && a.Scheme == b.Scheme && strings.EqualFold(a.Host, b.Host)
}
