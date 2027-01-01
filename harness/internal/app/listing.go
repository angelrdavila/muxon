package app

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/modelsdev"
	"github.com/angelrdavila/muxon/harness/internal/router"
)

const (
	// listingAge and catalogAge say how long muxon uses a list before it asks again.
	listingAge = time.Hour
	catalogAge = 24 * time.Hour
	// catalogTimeout limits the download of the public catalog, and priceTimeout how long a
	// new connection waits for the list of its provider.
	catalogTimeout = 30 * time.Second
	priceTimeout   = 10 * time.Second
	// catalogPause is the time after a failed download without another one.
	catalogPause = 10 * time.Minute
	// catalogFile names the kept public catalog. No provider has a name with a space.
	catalogFile = "public catalog"
)

// modelLister is a client of a provider that can be asked for its models.
type modelLister interface {
	ListModels(ctx context.Context) ([]provider.ModelInfo, error)
}

// keptCatalog is the public catalog as muxon keeps it.
type keptCatalog struct {
	URL       string            `json:"url"`
	Read      time.Time         `json:"read"`
	Providers modelsdev.Catalog `json:"providers"`
}

// catalogTurn lets one at a time download the public catalog, so that others who need it share
// the result. It holds when the last download failed, so that muxon does not wait for another
// one at once.
var catalogTurn = func() chan time.Time {
	turn := make(chan time.Time, 1)
	turn <- time.Time{}
	return turn
}()

// publicCatalog returns the public catalog, which knows prices that providers do not say. It
// is empty when the user turned it off or it can't be read. The error says that ctx ended
// before that was known.
func publicCatalog(ctx context.Context) (modelsdev.Catalog, error) {
	set, err := config.ModelCatalog()
	if err != nil {
		slog.Warn("the public catalog of models is not used", "err", err)
		return nil, nil
	}
	if set == config.NoModelCatalog {
		return nil, nil
	}
	url := cmp.Or(set, modelsdev.DefaultURL)
	kept := loadCatalog(url)
	if time.Since(kept.Read) < catalogAge {
		return kept.Providers, nil
	}
	var failed time.Time
	select {
	case failed = <-catalogTurn:
	case <-ctx.Done():
		return kept.Providers, ctx.Err()
	}
	defer func() { catalogTurn <- failed }()
	kept = loadCatalog(url)
	if time.Since(kept.Read) < catalogAge || time.Since(failed) < catalogPause {
		return kept.Providers, nil
	}
	loading, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	found, err := modelsdev.Fetch(loading, http.DefaultClient, url)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			failed = time.Now()
			slog.Warn("prices may be missing or old", "err", err)
		}
		return kept.Providers, ctx.Err()
	}
	failed = time.Time{}
	if err := config.SaveModelFile(catalogFile, keptCatalog{URL: url, Read: time.Now(), Providers: found}); err != nil {
		slog.Warn("the catalog of models is not kept", "err", err)
	}
	return found, nil
}

// loadCatalog returns the kept catalog from that address, or an empty one.
func loadCatalog(url string) keptCatalog {
	var kept keptCatalog
	if err := config.LoadModelFile(catalogFile, &kept); err != nil {
		slog.Warn("the kept catalog of models is not used", "err", err)
	}
	if kept.URL != url {
		return keptCatalog{}
	}
	return kept
}

// publicModels returns what the public catalog has for a provider.
func publicModels(ctx context.Context, id string, def config.ProviderDef) (modelsdev.Provider, error) {
	if def.MuxonServer {
		return modelsdev.Provider{}, nil
	}
	catalog, err := publicCatalog(ctx)
	found, _ := catalog.Find(id, def.BaseURL)
	return found, err
}

// account tells the keys and sign-ins of a provider apart without saying what they are.
func (c ProviderChoice) account() (name string, signIn bool) {
	if c.SignedIn() {
		return "", true
	}
	sum := sha256.Sum256([]byte("models of " + c.ID + "\x00" + c.Key()))
	return hex.EncodeToString(sum[:8]), false
}

// readWith reports whether c still has the key or sign-in that the list was read with.
func (c ProviderChoice) readWith(listing config.Listing) bool {
	name, signIn := c.account()
	return listing.Account == name && listing.SignIn == signIn
}

// dropOldListing forgets the list that was read with another key or sign-in than c has now,
// and reports whether there was one.
func (c ProviderChoice) dropOldListing() bool {
	kept, err := config.LoadListing(c.ID, c.Def.BaseURL)
	if err == nil && (len(kept.Models) == 0 || kept.Public || c.readWith(kept)) {
		return false
	}
	if err := config.DropListing(c.ID); err != nil {
		slog.Warn("an old list of models is still there", "provider", c.ID, "err", err)
	}
	return true
}

// askModels asks a provider for its models, adds what the public catalog knows about them and
// keeps the list for later sessions.
func askModels(ctx context.Context, lister modelLister, id string, def config.ProviderDef) ([]provider.ModelInfo, error) {
	asking, cancel := context.WithTimeout(ctx, listModelsTimeout)
	defer cancel()
	models, err := lister.ListModels(asking)
	if err != nil {
		return nil, err
	}
	listing := config.Listing{Address: def.BaseURL, Models: models}
	listing.Account, listing.SignIn = ProviderChoice{ID: id, Def: def}.account()
	keep(id, listing)
	public, err := publicModels(ctx, id, def)
	models = slices.Clone(models)
	for i, info := range models {
		if more, ok := public.Model(info.ID); ok {
			models[i] = info.Complete(more)
		}
	}
	listing.Models = models
	if err == nil {
		listing.Read = time.Now()
	}
	keep(id, listing)
	return models, nil
}

// keep saves a list. A failure is only logged, because the list works without it.
func keep(id string, listing config.Listing) {
	if err := config.SaveListing(id, listing); err != nil {
		slog.Warn("the list of models is not kept for the next session", "provider", id, "err", err)
	}
}

// refreshModels makes sure that muxon has a list of the provider that is younger than age: its
// own if c is ready and answers, or else the public one. The models of a provider on this computer are not
// kept.
func (c ProviderChoice) refreshModels(ctx context.Context, age time.Duration) error {
	if c.Local {
		return nil
	}
	ready := c.Ready()
	kept, err := config.LoadListing(c.ID, c.Def.BaseURL)
	if err != nil {
		slog.Warn("the kept list of models is not used", "provider", c.ID, "err", err)
	}
	if time.Since(kept.Read) < age && (!ready || !kept.Public && c.readWith(kept)) {
		return nil
	}
	if !ready {
		c.keepPublic(ctx)
		return nil
	}
	client, err := newClient(ProviderChoice{ID: c.ID, Title: c.Title, Def: c.Def}, ConnectOptions{})
	if err != nil {
		return err
	}
	lister, ok := client.(modelLister)
	if !ok {
		return fmt.Errorf("%s cannot list its models", c.Title)
	}
	_, err = askModels(ctx, lister, c.ID, c.Def)
	if err != nil && (len(kept.Models) == 0 || kept.Public || !c.readWith(kept)) {
		c.keepPublic(ctx)
	}
	return withoutKey(err, c.Key())
}

// keepPublic keeps what the public catalog lists for c, for when the provider can't be asked.
func (c ProviderChoice) keepPublic(ctx context.Context) {
	if public, _ := publicModels(ctx, c.ID, c.Def); len(public.Models) > 0 {
		keep(c.ID, config.Listing{Address: c.Def.BaseURL, Read: time.Now(), Public: true, Models: public.Models})
	}
}

// RefreshModels reads the models of the providers again, unless muxon did so lately. For a
// provider without a key it uses the public catalog. That costs nothing and sends no request
// to a model. [LoadSettings] and [config.LoadMergedManifest] then have the models. It returns
// why a provider did not answer, by its id.
func RefreshModels(ctx context.Context, providers []ProviderChoice) map[string]error {
	failed := map[string]error{}
	var (
		mu   sync.Mutex
		work sync.WaitGroup
	)
	for _, choice := range providers {
		work.Go(func() {
			if err := choice.refreshModels(ctx, listingAge); err != nil {
				mu.Lock()
				defer mu.Unlock()
				failed[choice.ID] = err
			}
		})
	}
	work.Wait()
	return failed
}

// KnowModel makes sure that manifest has the model that ref names, by its id or as
// provider/model. If it has not, KnowModel asks that provider for its models. An unknown
// model is no error here, because [config.Manifest.ResolveModel] reports it.
func KnowModel(ctx context.Context, manifest *config.Manifest, ref string) error {
	if md, err := manifest.ResolveModel(ref); err == nil {
		if md.Gone {
			slog.Warn("the provider does not list the model any longer", "provider", md.Provider, "model", md.Model)
		}
		return nil
	}
	id, _, _ := strings.Cut(ref, "/")
	if router.IsLocal(id, manifest.Providers[id]) {
		return router.InstallNamed(ctx, manifest, ref)
	}
	if _, ok := manifest.Providers[id]; !ok {
		return nil
	}
	choice, ok := FindProvider(id)
	if !ok {
		return nil
	}
	if err := choice.refreshModels(ctx, 0); err != nil {
		return fmt.Errorf("ask %s for its models: %w", id, err)
	}
	addKept(manifest, id)
	return nil
}

// learnModels starts to read the list of a provider, so that muxon knows what its models
// cost. add waits for that, but not for long, and adds the list to a manifest. stop gives up.
func learnModels(ctx context.Context, choice ProviderChoice) (add func(*config.Manifest), stop func()) {
	done := make(chan struct{})
	ctx, cancel := context.WithTimeout(ctx, priceTimeout)
	go func() {
		defer close(done)
		if err := choice.refreshModels(ctx, listingAge); err != nil && !errors.Is(err, context.Canceled) {
			slog.Warn("the provider did not list its models", "provider", choice.ID, "err", err)
		}
	}()
	add = func(manifest *config.Manifest) {
		<-done
		addKept(manifest, choice.ID)
	}
	return add, func() {
		cancel()
		<-done
	}
}

// addKept adds the kept list of a provider to manifest.
func addKept(manifest *config.Manifest, providerID string) {
	listing, err := config.LoadListing(providerID, manifest.Providers[providerID].BaseURL)
	if err == nil {
		err = manifest.AddListing(providerID, listing)
	}
	if err != nil {
		slog.Warn("the kept list of models is not used", "provider", providerID, "err", err)
	}
}

// lister returns the client to ask for the models of c's provider. The client in use may
// speak another API, which its model needs.
func (c Connection) lister() (modelLister, bool) {
	client := c.Provider
	def := c.definition()
	if usual := router.RouteOf(def, config.ModelDef{}); c.route != (router.Route{}) && c.route != usual {
		usualClient, err := newClient(ProviderChoice{ID: c.ProviderID, Title: c.Title, Def: def}, c.client)
		if err != nil {
			slog.Warn("the provider can't be asked for its models", "provider", c.ProviderID, "err", err)
			return nil, false
		}
		client = usualClient
	}
	lister, ok := client.(modelLister)
	return lister, ok
}
