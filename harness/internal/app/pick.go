package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

// unknownPrice is the price of a model when no list has it.
const unknownPrice = "price unknown"

// Offer is what a provider answered when it was asked for its models.
type Offer struct {
	Models []string
	// Err is why it did not answer.
	Err error
}

// Offers has the providers that were asked, by id.
type Offers map[string]Offer

// ModelOption is a model that the user can pick. Without a name it stands for the
// model that muxon chooses, because the models of the provider are not known yet.
type ModelOption struct {
	// Provider is the name of the provider for people.
	ProviderID, Provider, Name, Price string
	InUse                             bool
	// NeedsKey is set when the user has to connect the provider first.
	NeedsKey bool
	// cost is the amount in Price.
	cost modelCost
}

// ID tells the option apart from a model with the same name at another provider.
func (o ModelOption) ID() string { return url.PathEscape(o.ProviderID) + "/" + o.Name }

// Ref names the model of any provider, as "provider/model".
func (o ModelOption) Ref() string { return o.ProviderID + "/" + o.Name }

// Text is the name of the model, or what picking the option does.
func (o ModelOption) Text() string { return cmp.Or(o.Name, "Connect to see its models") }

// Note says what the model costs, and that its provider needs a key.
func (o ModelOption) Note() string {
	switch {
	case !o.NeedsKey:
		return o.Price
	case o.Price == "":
		return "needs a key"
	default:
		return o.Price + " · needs a key"
	}
}

// ModelGroup is a provider and its models.
type ModelGroup struct {
	ProviderID, Title string
	Models            []ModelOption
	// Missing says why there are no models.
	Missing string
	// NeedsKey is set when the user has to connect the provider first.
	NeedsKey bool
}

// ModelGroups are the models of all providers. The provider in use comes first, then those
// that are ready, then those that need a key. offers holds what the provider in use and those
// on this computer list themselves; for the others the groups have the models that muxon
// knows.
func ModelGroups(found Settings, conn Connection, offers Offers) []ModelGroup {
	var groups, locked []ModelGroup
	if conn.Provider != nil {
		title := conn.Title
		for _, p := range found.Providers {
			if p.ID == conn.ProviderID {
				title = p.Title
			}
		}
		groups = append(groups, ModelGroup{ProviderID: conn.ProviderID, Title: cmp.Or(title, conn.ProviderID), Models: ModelsInUse(conn, offers)})
	}
	for _, p := range found.Providers {
		switch {
		case conn.Provider != nil && p.ID == conn.ProviderID:
		case p.Ready():
			groups = append(groups, readyGroup(p, found.Models, offers))
		case !p.Local:
			if group := lockedGroup(p, found.Models); len(group.Models) > 0 {
				locked = append(locked, group)
			}
		}
	}
	groups = append(groups, locked...)
	for _, group := range groups {
		for i := range group.Models {
			group.Models[i].Provider = group.Title
		}
	}
	return groups
}

// OtherModels returns the models of the providers that conn does not use, with what they cost.
// With ask it first asks the providers, as [RefreshModels] does, and those on this computer.
// The error says which ones did not answer, and comes with the models that muxon knows.
func OtherModels(ctx context.Context, conn Connection, ask bool) ([]ModelOption, error) {
	offers := Offers{}
	var failed []error
	if ask {
		choices := slices.DeleteFunc(ProviderChoices(), func(c ProviderChoice) bool { return c.ID == conn.ProviderID })
		for id, err := range RefreshModels(ctx, choices) {
			failed = append(failed, fmt.Errorf("%s: %w", id, err))
		}
		offers = askLocal(ctx, choices)
	}
	found, err := LoadSettings()
	if err != nil {
		failed = append(failed, err)
	}
	var options []ModelOption
	for _, group := range ModelGroups(found, conn, offers) {
		if group.ProviderID != conn.ProviderID {
			options = append(options, group.Models...)
		}
	}
	return options, errors.Join(failed...)
}

// askLocal asks the servers on this computer for their models. One that does not run has none.
func askLocal(ctx context.Context, choices []ProviderChoice) Offers {
	offers := Offers{}
	var (
		mu   sync.Mutex
		work sync.WaitGroup
	)
	for _, choice := range choices {
		if !choice.Local {
			continue
		}
		work.Go(func() {
			names, err := choice.LocalModels(ctx)
			mu.Lock()
			defer mu.Unlock()
			offers[choice.ID] = Offer{Models: names, Err: err}
		})
	}
	work.Wait()
	return offers
}

// FilterOptions returns the models that contain every word of query, alone or together with
// the names of their provider, best first. Equally good ones are in that order.
func FilterOptions(options []ModelOption, query string, order ModelOrder) []ModelOption {
	options = SortOptions(options, order)
	if strings.TrimSpace(query) == "" {
		return options
	}
	found := map[ModelMatch][]ModelOption{}
	for _, option := range options {
		match := RankModelName(option.Name, option.Provider+" "+option.ProviderID, query, order)
		found[match] = append(found[match], option)
	}
	return slices.Concat(found[ExactMatch], found[NameMatch], found[ProviderMatch])
}

// FindRef returns the model that ref names with its provider, as [ModelOption.Ref] writes it
// or with a space in place of the first slash.
func FindRef(options []ModelOption, ref string) (ModelOption, bool) {
	i := slices.IndexFunc(options, func(o ModelOption) bool {
		return strings.EqualFold(o.Ref(), ref) || strings.EqualFold(o.ProviderID+" "+o.Name, ref)
	})
	if i < 0 {
		return ModelOption{}, false
	}
	return options[i], true
}

// FindOption returns the model that ref names, as [FindRef] does or by the name of a model
// that only one provider has.
func FindOption(options []ModelOption, ref string) (ModelOption, bool) {
	if option, ok := FindRef(options, ref); ok {
		return option, true
	}
	var named []ModelOption
	for _, option := range options {
		if strings.EqualFold(option.Name, ref) {
			named = append(named, option)
		}
	}
	if len(named) == 1 {
		return named[0], true
	}
	return ModelOption{}, false
}

// ModelsInUse are the models of conn's provider. The one in use comes first.
func ModelsInUse(conn Connection, offers Offers) []ModelOption {
	names := conn.KnownModels()
	if offer, ok := offers[conn.ProviderID]; ok && offer.Err == nil {
		names = append([]string{conn.Model}, offer.Models...)
	}
	return conn.Options(names)
}

// Options describes models of the provider by their names.
func (c Connection) Options(names []string) []ModelOption {
	var prices map[string]modelPrice
	if c.Manifest != nil {
		prices = pricesOf(c.Manifest.Models, c.ProviderID)
	}
	models := modelOptions(c.ProviderID, names, prices, modelPrice{text: unknownPrice})
	for i := range models {
		models[i].InUse = models[i].Name == c.Model
	}
	return models
}

func readyGroup(p ProviderInfo, known []config.ModelDef, offers Offers) ModelGroup {
	offer, asked := offers[p.ID]
	names := offer.Models
	if !asked || offer.Err != nil {
		names = pickable(known, p.ID)
	}
	prices := pricesOf(known, p.ID)
	group := ModelGroup{ProviderID: p.ID, Title: p.Title}
	unlisted := modelPrice{text: unknownPrice}
	if p.Local {
		unlisted = modelPrice{text: "free", cost: modelCost{known: true}}
	}
	group.Models = modelOptions(p.ID, names, prices, unlisted)
	switch {
	case len(group.Models) > 0:
	case !p.Local:
		group.Models = []ModelOption{{ProviderID: p.ID}}
	case !asked:
		group.Missing = "Looking for its models…"
	case offer.Err != nil && p.Def.BaseURL == "":
		group.Missing = offer.Err.Error()
	case offer.Err != nil:
		group.Missing = "Not running at " + p.Def.BaseURL
	default:
		group.Missing = "It has no models yet"
	}
	return group
}

func lockedGroup(p ProviderInfo, known []config.ModelDef) ModelGroup {
	prices := pricesOf(known, p.ID)
	group := ModelGroup{ProviderID: p.ID, Title: p.Title, NeedsKey: true}
	group.Models = modelOptions(p.ID, pickable(known, p.ID), prices, modelPrice{text: unknownPrice})
	for i := range group.Models {
		group.Models[i].NeedsKey = true
	}
	return group
}

// pickable returns the models of a provider to offer: those that it still has.
func pickable(known []config.ModelDef, providerID string) []string {
	var names []string
	for _, md := range known {
		if md.Provider == providerID && !md.Gone && !md.Hidden {
			names = append(names, md.Model)
		}
	}
	return names
}

// modelPrice is a price in words and as an amount.
type modelPrice struct {
	text string
	cost modelCost
}

// pricesOf returns the known prices of a provider's models, by name.
func pricesOf(known []config.ModelDef, providerID string) map[string]modelPrice {
	prices := map[string]modelPrice{}
	for i := range known {
		md := &known[i]
		if _, found := prices[md.Model]; found || md.Provider != providerID {
			continue
		}
		if text := priceOf(md); text != "" {
			prices[md.Model] = modelPrice{text: text, cost: costOf(md)}
		}
	}
	return prices
}

// modelOptions describes models by their names. One that is not in prices costs unlisted.
func modelOptions(providerID string, names []string, prices map[string]modelPrice, unlisted modelPrice) []ModelOption {
	var options []ModelOption
	seen := map[string]bool{"": true}
	for _, name := range names {
		if !seen[name] {
			seen[name] = true
			price, found := prices[name]
			if !found {
				price = unlisted
			}
			options = append(options, ModelOption{ProviderID: providerID, Name: name, Price: price.text, cost: price.cost})
		}
	}
	return options
}
