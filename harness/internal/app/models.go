package app

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/ollama"
	"github.com/angelrdavila/muxon/harness/internal/router"
)

const listModelsTimeout = 15 * time.Second

// ModelList is what a provider says it offers.
type ModelList struct {
	// ProviderID is the provider that answered.
	ProviderID string
	Models     []provider.ModelInfo
	// local holds the models of a local provider, with their settings.
	local []config.ModelDef
}

// NonChat returns the models that the provider says cannot chat.
func (l ModelList) NonChat() []provider.ModelInfo {
	var out []provider.ModelInfo
	for _, info := range l.Models {
		if info.NonChat() {
			out = append(out, info)
		}
	}
	return out
}

// UnknownKind counts the models whose kind the provider does not tell.
func (l ModelList) UnknownKind() int {
	n := 0
	for _, info := range l.Models {
		if !info.NonChat() && info.Kind == "" {
			n++
		}
	}
	return n
}

// CanListModels reports whether the provider can be asked for its models.
func (c Connection) CanListModels() bool {
	if _, ok := c.Provider.(*ollama.Client); ok {
		return true
	}
	_, ok := c.lister()
	return ok
}

// ListModels asks the provider for its models. What it does not say about them comes from the
// public catalog.
func (c Connection) ListModels(ctx context.Context) (ModelList, error) {
	_, isOllama := c.Provider.(*ollama.Client)
	def := c.definition()
	if isOllama || router.RunsFiles(def) {
		ctx, cancel := context.WithTimeout(ctx, listModelsTimeout)
		defer cancel()
		local, err := router.ModelsOf(ctx, c.ProviderID, def)
		list := ModelList{ProviderID: c.ProviderID, local: local}
		for _, model := range local {
			list.Models = append(list.Models, provider.ModelInfo{ID: model.Model, Kind: provider.KindChat})
		}
		return list, err
	}
	lister, ok := c.lister()
	if !ok {
		return ModelList{}, fmt.Errorf("%s cannot list its models", c.ProviderID)
	}
	models, err := askModels(ctx, lister, c.ProviderID, def)
	return ModelList{ProviderID: c.ProviderID, Models: models}, err
}

// definition is how the manifest defines the provider.
func (c Connection) definition() config.ProviderDef {
	if c.Manifest == nil {
		return config.ProviderDef{}
	}
	return c.Manifest.Providers[c.ProviderID]
}

// AddModels makes the listed models known, so that [Connection.SetModel] uses
// their settings and prices.
func (c *Connection) AddModels(list ModelList) error {
	if len(list.Models) == 0 {
		return nil
	}
	manifest, err := manifestCopy(c.Manifest)
	if err != nil {
		return err
	}
	if len(list.local) > 0 {
		id := list.local[0].Provider
		router.InstallLocal(manifest, id, manifest.Providers[id], list.local)
	} else if err := c.addListed(manifest, list); err != nil {
		return err
	}
	c.Manifest = manifest
	return nil
}

// addListed adds the listed models to manifest. The model in use keeps what c knows about it
// and the list does not say.
func (c Connection) addListed(manifest *config.Manifest, list ModelList) error {
	var known config.Capabilities
	id := manifest.Roles["worker"].ModelID
	if md, err := manifest.ResolveModel(id); err == nil {
		known = md.Capabilities
	}
	if err := manifest.AddListing(cmp.Or(list.ProviderID, c.ProviderID), config.Listing{Models: list.Models}); err != nil {
		return err
	}
	md, err := manifest.ResolveModel(id)
	if err != nil || !md.Listed {
		return nil
	}
	assumed := md.Capabilities.WindowAssumed
	fillProfile(&md.Capabilities, known)
	md.Capabilities.WindowAssumed = assumed && known.WindowAssumed
	return nil
}

// ChatModels returns the listed models that can chat: the current one, then those
// with a known price, then the rest.
func (c Connection) ChatModels(list ModelList) []string {
	var names []string
	for _, info := range list.Models {
		if !info.NonChat() {
			names = append(names, info.ID)
		}
	}
	var prices map[string]modelPrice
	if c.Manifest != nil {
		prices = pricesOf(c.Manifest.Models, c.ProviderID)
	}
	sort.SliceStable(names, func(i, j int) bool { return prices[names[i]].text != "" && prices[names[j]].text == "" })
	return c.currentFirst(names)
}

// KnownModels returns the provider's models in the manifest, the current one first.
func (c Connection) KnownModels() []string {
	if c.Manifest == nil {
		return c.currentFirst(nil)
	}
	return c.currentFirst(pickable(c.Manifest.Models, c.ProviderID))
}

func (c Connection) currentFirst(names []string) []string {
	if c.Model == "" {
		return names
	}
	out := []string{c.Model}
	for _, name := range names {
		if name != c.Model {
			out = append(out, name)
		}
	}
	return out
}

// ModelPrice describes the manifest's price for a model of the provider. It is
// empty when the manifest has no price.
func (c Connection) ModelPrice(name string) string {
	if c.Manifest == nil {
		return ""
	}
	return ModelPrice(c.Manifest.Models, c.ProviderID, name)
}

// ModelPrice describes the price that models have for a model of a provider. It is
// empty when they have none.
func ModelPrice(models []config.ModelDef, providerID, name string) string {
	for i := range models {
		if models[i].Provider != providerID || models[i].Model != name {
			continue
		}
		if price := priceOf(&models[i]); price != "" {
			return price
		}
	}
	return ""
}

// priceOf describes the price of a model, or returns "" if muxon does not know it.
func priceOf(md *config.ModelDef) string {
	switch {
	case md.PlanPays:
		return "included in your plan"
	case md.Free && md.PriceNote != "":
		return "free, " + md.PriceNote
	case md.Free:
		return "free"
	case md.InputPerM > 0 || md.OutputPerM > 0:
		return "$" + dollars(md.InputPerM) + " in / $" + dollars(md.OutputPerM) + " out per 1M"
	default:
		return ""
	}
}

// dollars writes an amount with cents, and with more digits if it would be wrong otherwise.
func dollars(amount float64) string {
	text := strconv.FormatFloat(amount, 'f', 2, 64)
	if shown, err := strconv.ParseFloat(text, 64); err == nil && math.Abs(shown-amount) <= amount/100 {
		return text
	}
	return strconv.FormatFloat(amount, 'g', 2, 64)
}

// SetModel makes name the model of the next goals.
func (c *Connection) SetModel(name string) error {
	manifest, err := manifestCopy(c.Manifest)
	if err != nil {
		return err
	}
	next := *c
	if next.ProviderID == "" {
		next.ProviderID = WorkerProvider(manifest)
	}
	installWorkerModel(manifest, next.ProviderID, name)
	next.Manifest, next.Model, next.ModelGuessed = manifest, name, false
	if _, ok := c.Provider.(*ollama.Client); ok {
		// An Ollama client carries the context window of one model.
		bind, err := router.ResolveWorker(manifest, "")
		if err != nil {
			return err
		}
		if next.Provider, err = router.NewProvider(bind); err != nil {
			return err
		}
	}
	if err := next.reroute(); err != nil {
		return err
	}
	*c = next
	return nil
}

// reroute replaces the client if the model in use needs another API or address than the one
// that the client was made for.
func (c *Connection) reroute() error {
	if c.Provider == nil || c.route == (router.Route{}) {
		return nil
	}
	worker, err := c.Manifest.ResolveRole("worker")
	if err != nil {
		return err
	}
	choice := ProviderChoice{ID: c.ProviderID, Title: c.Title, Def: c.definition(), Model: *worker}
	route := routeOf(choice)
	if route == c.route {
		return nil
	}
	if c.Provider, err = newClient(choice, c.client); err != nil {
		return err
	}
	c.route = route
	return nil
}

// routeOf returns how muxon reaches the model of choice. It is zero with a sign-in, which has
// one address for every model.
func routeOf(choice ProviderChoice) router.Route {
	if choice.Def.SignIn != nil && choice.SignedIn() {
		return router.Route{}
	}
	return router.RouteOf(choice.Def, choice.Model)
}

// ModelDef describes a model of the provider as [Connection.SetModel] would use it.
func (c Connection) ModelDef(name string) (config.ModelDef, error) {
	if err := c.SetModel(name); err != nil {
		return config.ModelDef{}, err
	}
	def, err := c.Manifest.ResolveRole("worker")
	if err != nil {
		return config.ModelDef{}, err
	}
	return *def, nil
}

// WorkerProvider returns the provider of the manifest's worker model, or "". A nil
// manifest means the built-in one.
func WorkerProvider(manifest *config.Manifest) string {
	if manifest == nil {
		embedded, err := config.LoadEmbeddedManifest()
		if err != nil {
			return ""
		}
		manifest = embedded
	}
	worker, err := manifest.ResolveRole("worker")
	if err != nil {
		return ""
	}
	return worker.Provider
}

// installWorkerModel points the worker role at modelName.
// Capabilities are copied from the current worker on the same provider so the
// new model keeps that endpoint's tool protocol, unless that is a fallback for models
// without native tools. Then the new model may still have them. Whether the model sees
// pictures has nothing to do with the endpoint, so that is left open. The context window
// is the best guess until the server says more.
func installWorkerModel(manifest *config.Manifest, providerID, modelName string) {
	if _, ok := manifest.Providers[providerID]; !ok {
		manifest.Providers[providerID] = config.ProviderDef{API: "openai_chat"}
	}
	caps := config.Capabilities{}
	if cur, err := manifest.ResolveRole("worker"); err == nil && cur.Provider == providerID {
		caps = cur.Capabilities
		caps.Vision = nil
		caps.WindowAssumed = true
		caps.ProtocolAssumed = caps.ToolProtocol != "native"
	}
	config.ApplyDefaults(&caps)
	for i := range manifest.Models {
		if manifest.Models[i].Provider == providerID && manifest.Models[i].Model == modelName {
			if manifest.Models[i].Listed {
				fillProfile(&manifest.Models[i].Capabilities, caps)
			}
			manifest.Roles["worker"] = config.RoleDef{ModelID: manifest.Models[i].ID}
			return
		}
	}
	id := providerID + "/" + modelName
	if _, err := manifest.ResolveModel(id); err == nil {
		id += "-worker"
	}
	manifest.Models = append(manifest.Models, config.ModelDef{
		ID:           id,
		Provider:     providerID,
		Model:        modelName,
		Capabilities: caps,
		PlanPays:     manifest.Providers[providerID].PlanPays,
	})
	manifest.Roles["worker"] = config.RoleDef{ModelID: id}
}

// fillProfile takes from usual, the capabilities of another model of the provider, what the
// list does not say about a model.
func fillProfile(listed *config.Capabilities, usual config.Capabilities) {
	if listed.WindowAssumed {
		listed.ContextWindow = usual.ContextWindow
	}
	if listed.ProtocolAssumed {
		listed.ToolProtocol, listed.ProtocolAssumed = usual.ToolProtocol, usual.ProtocolAssumed
	}
	listed.EditFormat, listed.PromptVariant = usual.EditFormat, usual.PromptVariant
	listed.StructuredOut = usual.StructuredOut
	listed.MaxOutput = cmp.Or(listed.MaxOutput, usual.MaxOutput)
	listed.ParallelToolCalls = usual.ParallelToolCalls
}

// FilterModels returns the names that contain every word of query, alone or
// together with the provider's name. An exact name comes first, then names that
// contain every word, then those that need the provider's name.
func (c Connection) FilterModels(names []string, query string) []string {
	if strings.TrimSpace(query) == "" {
		return names
	}
	provider := c.ProviderTitle() + " " + c.ProviderID
	found := map[ModelMatch][]string{}
	for _, name := range names {
		match := MatchModelName(name, provider, query)
		found[match] = append(found[match], name)
	}
	return append(append(found[ExactMatch], found[NameMatch]...), found[ProviderMatch]...)
}

// ModelMatch says how well a model fits what the user typed. A higher one is better.
type ModelMatch int

// The matches, from none to the exact name.
const (
	NoMatch ModelMatch = iota
	// ProviderMatch needs the names of the provider to contain every word.
	ProviderMatch
	// NameMatch has every word in the name of the model.
	NameMatch
	ExactMatch
)

// MatchModelName compares a model with query. provider holds every name of its provider.
func MatchModelName(name, provider, query string) ModelMatch {
	terms := strings.Fields(strings.ToLower(query))
	lower := strings.ToLower(name)
	switch {
	case strings.EqualFold(name, strings.TrimSpace(query)):
		return ExactMatch
	case containsAll(lower, terms):
		return NameMatch
	case containsAll(lower+" "+strings.ToLower(provider), terms):
		return ProviderMatch
	default:
		return NoMatch
	}
}

// RankModelName compares a model with query for a list in that order. In a sorted list only the
// exact name goes before the other matches.
func RankModelName(name, provider, query string, order ModelOrder) ModelMatch {
	match := MatchModelName(name, provider, query)
	if order.Sorts() && match == ProviderMatch {
		return NameMatch
	}
	return match
}

// ProviderTitle is the provider's name for people.
func (c Connection) ProviderTitle() string {
	if c.Title != "" {
		return c.Title
	}
	if choice, ok := FindProvider(c.ProviderID); ok {
		return choice.Title
	}
	return c.ProviderID
}

// MatchModel returns the name equal to query, or the only one that contains every
// word of it.
func MatchModel(names []string, query string) (string, bool) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", false
	}
	terms := strings.Fields(strings.ToLower(query))
	var hits []string
	for _, name := range names {
		if strings.EqualFold(name, query) {
			return name, true
		}
		if containsAll(strings.ToLower(name), terms) {
			hits = append(hits, name)
		}
	}
	if len(hits) == 1 {
		return hits[0], true
	}
	return "", false
}

func containsAll(text string, terms []string) bool {
	for _, term := range terms {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}
