package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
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

// loadingCatalog makes those who need the public catalog at the same time share a download.
// failed is when the last one failed, so that muxon does not wait for it again at once.
var loadingCatalog struct {
	sync.Mutex
	failed time.Time
}

// publicCatalog returns the public catalog, which knows prices that providers do not say. It
// is empty when the user turned it off or it can't be read.
func publicCatalog(ctx context.Context) modelsdev.Catalog {
	set, err := config.ModelCatalog()
	if err != nil {
		slog.Warn("the public catalog of models is not used", "err", err)
		return nil
	}
	if set == config.NoModelCatalog {
		return nil
	}
	url := cmp.Or(set, modelsdev.DefaultURL)
	loadingCatalog.Lock()
	defer loadingCatalog.Unlock()
	var kept keptCatalog
	if err := config.LoadModelFile(catalogFile, &kept); err != nil {
		slog.Warn("the kept catalog of models is not used", "err", err)
	}
	if kept.URL != url {
		kept = keptCatalog{}
	}
	if time.Since(kept.Read) < catalogAge || time.Since(loadingCatalog.failed) < time.Minute {
		return kept.Providers
	}
	ctx, cancel := context.WithTimeout(ctx, catalogTimeout)
	defer cancel()
	found, err := modelsdev.Fetch(ctx, http.DefaultClient, url)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			loadingCatalog.failed = time.Now()
		}
		slog.Warn("prices may be missing or old", "err", err)
		return kept.Providers
	}
	if err := config.SaveModelFile(catalogFile, keptCatalog{URL: url, Read: time.Now(), Providers: found}); err != nil {
		slog.Warn("the catalog of models is not kept", "err", err)
	}
	return found
}

// publicModels returns what the public catalog has for a provider.
func publicModels(ctx context.Context, id string, def config.ProviderDef) modelsdev.Provider {
	if def.MuxonServer {
		return modelsdev.Provider{}
	}
	found, _ := publicCatalog(ctx).Find(id, def.BaseURL)
	return found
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
	public := publicModels(ctx, id, def)
	for i, info := range models {
		if more, ok := public.Model(info.ID); ok {
			models[i] = info.Complete(more)
		}
	}
	keep(id, config.Listing{Address: def.BaseURL, Read: time.Now(), Models: models})
	return models, nil
}

// keep saves a list. A failure is only logged, because the list works without it.
func keep(id string, listing config.Listing) {
	if err := config.SaveListing(id, listing); err != nil {
		slog.Warn("the list of models is not kept for the next session", "provider", id, "err", err)
	}
}

// refreshModels makes sure that muxon has a recent list of the provider: its own if c is
// ready, or else the public one. The models of a provider on this computer are not kept.
func (c ProviderChoice) refreshModels(ctx context.Context) error {
	if c.Local {
		return nil
	}
	ready := c.Ready()
	kept, err := config.LoadListing(c.ID, c.Def.BaseURL)
	if err != nil {
		slog.Warn("the kept list of models is not used", "provider", c.ID, "err", err)
	}
	if time.Since(kept.Read) < listingAge && (!ready || !kept.Public) {
		return nil
	}
	if !ready {
		if public := publicModels(ctx, c.ID, c.Def); len(public.Models) > 0 {
			keep(c.ID, config.Listing{Address: c.Def.BaseURL, Read: time.Now(), Public: true, Models: public.Models})
		}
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
	return withoutKey(err, c.Key())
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
			if err := choice.refreshModels(ctx); err != nil {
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
			return fmt.Errorf("%s does not offer %s any longer", md.Provider, md.Model)
		}
		return nil
	}
	id, _, _ := strings.Cut(ref, "/")
	def, ok := manifest.Providers[id]
	if !ok {
		return nil
	}
	if router.IsLocal(id, def) {
		return router.InstallNamed(ctx, manifest, ref)
	}
	choice, ok := FindProvider(id)
	if !ok {
		return nil
	}
	if err := choice.refreshModels(ctx); err != nil {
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
		if err := choice.refreshModels(ctx); err != nil && !errors.Is(err, context.Canceled) {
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
