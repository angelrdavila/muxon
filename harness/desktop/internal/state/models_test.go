package state

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// ready is a provider whose key comes from there, or a local one.
func ready(id, title string, key config.KeySource, local bool) app.ProviderInfo {
	return app.ProviderInfo{
		ProviderChoice: app.ProviderChoice{ID: id, Title: title, Local: local, Def: config.ProviderDef{BaseURL: "http://" + id}},
		KeyFrom:        key,
	}
}

// groups writes each group as "Title: model (price)*, …", with * at the one in use.
func groups(found app.Settings, conn app.Connection, offers Offers) string {
	var lines []string
	for _, group := range ModelGroups(found, conn, offers) {
		var models []string
		for _, option := range group.Models {
			text := option.Text()
			if option.Price != "" {
				text += " (" + option.Price + ")"
			}
			if option.InUse {
				text += "*"
			}
			models = append(models, text)
		}
		lines = append(lines, group.Title+": "+strings.Join(models, ", ")+group.Missing)
	}
	return strings.Join(lines, "\n")
}

func TestModelGroups(t *testing.T) {
	known := []config.ModelDef{
		{ID: "z1", Provider: "zorp", Model: "org/one", InputPerM: 1, OutputPerM: 2},
		{ID: "z3", Provider: "zorp", Model: "org/three"},
		{ID: "m1", Provider: "made-up", Model: "org/one", Free: true},
		{ID: "l1", Provider: "locked", Model: "org/one"},
	}
	found := app.Settings{Models: known, Providers: []app.ProviderInfo{
		ready("locked", "Locked", config.KeyNotFound, false),
		ready("made-up", "Made Up", config.KeyInKeyring, false),
		ready("zorp", "Zorp", config.KeyInEnv, false),
		ready("vague", "Vague", config.KeyInEnv, false),
		ready("here", "Here", config.KeyNotFound, true),
	}}
	price := app.ModelPrice(known, "zorp", "org/one")
	if price == "" {
		t.Fatal("org/one of zorp has no price")
	}
	zorp := app.Connection{ProviderID: "zorp", Model: "org/two", Provider: scripted.New(nil), Manifest: &config.Manifest{Models: known}}
	const others = "Vague: Connect to see its models\n"
	for _, tt := range []struct {
		name   string
		conn   app.Connection
		offers Offers
		want   string
	}{
		{
			"no connection", app.Connection{}, nil,
			"Made Up: org/one (free)\nZorp: org/one (" + price + "), org/three\n" + others + "Here: Looking for its models…",
		},
		{
			"the provider in use comes first, with what it lists", zorp,
			Offers{"zorp": {Models: []string{"org/one", "org/two", "org/new"}}, "here": {Models: []string{"tiny"}}},
			"Zorp: org/two*, org/one (" + price + "), org/new\nMade Up: org/one (free)\n" + others + "Here: tiny (free)",
		},
		{
			"the local server does not answer", app.Connection{}, Offers{"here": {Err: errors.New("refused")}},
			"Made Up: org/one (free)\nZorp: org/one (" + price + "), org/three\n" + others + "Here: Not running at http://here",
		},
		{
			"the local server has nothing", app.Connection{}, Offers{"here": {}},
			"Made Up: org/one (free)\nZorp: org/one (" + price + "), org/three\n" + others + "Here: It has no models yet",
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := groups(found, tt.conn, tt.offers); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}

	seen := map[string]bool{}
	for _, group := range ModelGroups(found, zorp, nil) {
		for _, option := range group.Models {
			if seen[option.ID()] || option.ProviderID != group.ProviderID {
				t.Errorf("%q of %s can't be told apart from another model", option.ID(), group.Title)
			}
			seen[option.ID()] = true
		}
	}
	if a, b := (ModelOption{ProviderID: "a", Name: "b/c"}), (ModelOption{ProviderID: "a/b", Name: "c"}); a.ID() == b.ID() {
		t.Errorf("both are %q", a.ID())
	}
}

func TestModelsInUseWithoutAList(t *testing.T) {
	conn := app.Connection{ProviderID: "gone", Model: "org/one", Provider: scripted.New(nil), Manifest: &config.Manifest{}}
	want := []ModelOption{{ProviderID: "gone", Name: "org/one", InUse: true}}
	for _, offers := range []Offers{nil, {"gone": {Err: errors.New("no list")}}, {"gone": {}}} {
		if got := ModelsInUse(conn, offers); !reflect.DeepEqual(got, want) {
			t.Errorf("ModelsInUse(%v) = %+v, want the model in use", offers, got)
		}
	}
	if got := groups(app.Settings{}, conn, nil); got != "gone: org/one*" {
		t.Errorf("a provider that the settings no longer have: %q", got)
	}
}

func TestInUse(t *testing.T) {
	manifest := &config.Manifest{Models: []config.ModelDef{{ID: "z", Provider: "zorp", Model: "org/one", Free: true}, {ID: "l", Provider: "lan", Model: "org/one", InputPerM: 1}}}
	on := func(provider, model string) app.Connection {
		return app.Connection{ProviderID: provider, Model: model, Provider: scripted.New(nil), Manifest: manifest}
	}
	started := []app.Event{app.GoalStarted{Text: "x", ProviderID: "zorp", Model: "org/one"}}
	stronger := append(started, engine(observability.Event{Type: "escalate", ToModel: "org/big"}))
	for _, tt := range []struct {
		name       string
		events     []app.Event
		conn       app.Connection
		connecting string
		// want is the status line, the picker and the price.
		want string
	}{
		{"nothing connected", nil, app.Connection{}, "", "No model is connected | Choose a model | "},
		{"connecting the first one", nil, app.Connection{}, "Zorp", "Connecting to Zorp | Connecting to Zorp | "},
		{"connecting another one", nil, on("zorp", "org/one"), "LAN", "Connecting to LAN | Connecting to LAN | free"},
		{"idle", nil, on("zorp", "org/one"), "", "org/one | org/one | free"},
		{"no name", nil, on("zorp", ""), "", "Default model | Default model | unknown"},
		{"running", started, on("zorp", "org/one"), "", "org/one | org/one | free"},
		{"another model while it runs", started, on("zorp", "org/two"), "", "org/one | Next goal: org/two | free"},
		{"the same name at another provider while it runs", started, on("lan", "org/one"), "", "org/one | Next goal: org/one of lan | free"},
		{"a stronger model while it runs", stronger, on("zorp", "org/one"), "", "org/big | Next goal: org/one | unknown"},
		{"after the goal", append(started, done), on("zorp", "org/two"), "", "org/two | org/two | unknown"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			chat := NewChat(app.Snapshot{})
			for _, ev := range tt.events {
				chat.Apply(ev)
			}
			use := InUse(chat.Status(), tt.conn, tt.connecting)
			if got := fmt.Sprintf("%s | %s | %s", use.Status(), use.Label(), use.Price); got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
			if next := strings.HasPrefix(use.Label(), "Next goal"); strings.Contains(use.Sentence(), "next goal") != next {
				t.Errorf("the settings say %q, and the picker %q", use.Sentence(), use.Label())
			}
		})
	}
}
