package state

import (
	"cmp"
	"net/url"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

// ModelInUse is the model of a chat, for every part of the window that shows it.
type ModelInUse struct {
	// Connecting is the provider that is being connected, or empty.
	Connecting string
	// Name is the model that works now, or empty when no provider is connected.
	Name string
	// Price says what the model costs, or that muxon does not know it.
	Price string
	// Next is the model of the next goal. It is set only while a goal runs with another
	// one, because a running goal keeps its model. It names the provider if both models
	// have the same name.
	Next string
}

// InUse returns the model that a chat with that status and connection uses.
func InUse(status Status, conn app.Connection, connecting string) ModelInUse {
	use := ModelInUse{Connecting: connecting}
	if conn.Provider == nil {
		return use
	}
	provider := conn.ProviderID
	use.Name = cmp.Or(conn.Model, status.Usage.Model, "Default model")
	if working := cmp.Or(status.Model, status.Usage.Model); status.Running && working != "" {
		provider, use.Name = cmp.Or(status.ProviderID, conn.ProviderID), working
	}
	switch {
	case conn.Model == "":
	case use.Name != conn.Model:
		use.Next = conn.Model
	case provider != conn.ProviderID:
		use.Next = conn.Model + " of " + conn.ProviderTitle()
	}
	if conn.Manifest != nil {
		use.Price = app.ModelPrice(conn.Manifest.Models, provider, use.Name)
	}
	use.Price = cmp.Or(use.Price, "unknown")
	return use
}

// Status names the model that works now, or says why there is none.
func (m ModelInUse) Status() string {
	switch {
	case m.Connecting != "":
		return "Connecting to " + m.Connecting
	case m.Name == "":
		return "No model is connected"
	default:
		return m.Name
	}
}

// Label is the text of the model picker: the model that the next goal uses.
func (m ModelInUse) Label() string {
	switch {
	case m.Connecting != "":
		return m.Status()
	case m.Name == "":
		return "Choose a model"
	case m.Next != "":
		return "Next goal: " + m.Next
	default:
		return m.Name
	}
}

// Sentence says which model muxon works with, and which one it uses next.
func (m ModelInUse) Sentence() string {
	switch {
	case m.Name == "":
		return m.Status() + "."
	case m.Next != "":
		return "The next goal uses " + m.Next + ". The running goal keeps " + m.Name + "."
	default:
		return "muxon works with " + m.Name + ". Price: " + m.Price + "."
	}
}

// Start says from when a chat uses a model that the user picked.
type Start int

// The starts.
const (
	// NewChats means that no chat is open.
	NewChats Start = iota
	Now
	// NextGoal means that a goal runs, which keeps its model.
	NextGoal
)

// PickedText says after a choice which model muxon uses.
func PickedText(model string, start Start) string {
	if start == NextGoal {
		return "The next goal uses " + model + ". The running goal keeps its model."
	}
	return "muxon now works with " + model + "."
}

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
	ProviderID, Name, Price string
	InUse                   bool
}

// ID tells the option apart from a model with the same name at another provider.
func (o ModelOption) ID() string { return url.PathEscape(o.ProviderID) + "/" + o.Name }

// Text is the name of the model, or what picking the option does.
func (o ModelOption) Text() string { return cmp.Or(o.Name, "Connect to see its models") }

// ModelGroup is a provider that is ready to use, and its models.
type ModelGroup struct {
	ProviderID, Title string
	Models            []ModelOption
	// Missing says why there are no models.
	Missing string
}

// ModelGroups are the models that the user can pick without setting anything up. The
// provider in use comes first. offers holds what providers list themselves; for the
// others the groups have the models that muxon knows.
func ModelGroups(found app.Settings, conn app.Connection, offers Offers) []ModelGroup {
	var groups []ModelGroup
	if conn.Provider != nil {
		title := conn.Title
		if p, ok := FindProvider(found, conn.ProviderID); ok {
			title = p.Title
		}
		groups = append(groups, ModelGroup{ProviderID: conn.ProviderID, Title: cmp.Or(title, conn.ProviderID), Models: ModelsInUse(conn, offers)})
	}
	for _, p := range found.Providers {
		if p.Ready() && (conn.Provider == nil || p.ID != conn.ProviderID) {
			groups = append(groups, readyGroup(p, found.Models, offers))
		}
	}
	return groups
}

// ModelsInUse are the models of conn's provider. The one in use comes first.
func ModelsInUse(conn app.Connection, offers Offers) []ModelOption {
	names := conn.KnownModels()
	if offer, ok := offers[conn.ProviderID]; ok && offer.Err == nil {
		names = append([]string{conn.Model}, offer.Models...)
	}
	models := modelOptions(conn.ProviderID, names, conn.ModelPrice)
	for i := range models {
		models[i].InUse = models[i].Name == conn.Model
	}
	return models
}

func readyGroup(p app.ProviderInfo, known []config.ModelDef, offers Offers) ModelGroup {
	offer, asked := offers[p.ID]
	names := offer.Models
	if !asked || offer.Err != nil {
		names = nil
		for _, md := range known {
			if md.Provider == p.ID {
				names = append(names, md.Model)
			}
		}
	}
	group := ModelGroup{ProviderID: p.ID, Title: p.Title}
	group.Models = modelOptions(p.ID, names, func(name string) string {
		price := app.ModelPrice(known, p.ID, name)
		if price == "" && p.Local {
			price = "free"
		}
		return price
	})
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

func modelOptions(providerID string, names []string, price func(string) string) []ModelOption {
	var options []ModelOption
	seen := map[string]bool{"": true}
	for _, name := range names {
		if !seen[name] {
			seen[name] = true
			options = append(options, ModelOption{ProviderID: providerID, Name: name, Price: price(name)})
		}
	}
	return options
}
