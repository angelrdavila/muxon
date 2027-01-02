package app

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// ready is a provider whose key comes from there, or a local one.
func ready(id, title string, key config.KeySource, local bool) ProviderInfo {
	return ProviderInfo{
		ProviderChoice: ProviderChoice{ID: id, Title: title, Local: local, Def: config.ProviderDef{BaseURL: "http://" + id}},
		KeyFrom:        key,
	}
}

// groups writes each group as "Title: model (price)*, …", with * at the one in use.
func groups(found Settings, conn Connection, offers Offers) string {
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
	found := Settings{Models: known, Providers: []ProviderInfo{
		ready("locked", "Locked", config.KeyNotFound, false),
		ready("made-up", "Made Up", config.KeyInKeyring, false),
		ready("zorp", "Zorp", config.KeyInEnv, false),
		ready("vague", "Vague", config.KeyInEnv, false),
		ready("here", "Here", config.KeyNotFound, true),
	}}
	price := ModelPrice(known, "zorp", "org/one")
	if price == "" {
		t.Fatal("org/one of zorp has no price")
	}
	zorp := Connection{ProviderID: "zorp", Model: "org/two", Provider: scripted.New(nil), Manifest: &config.Manifest{Models: known}}
	const (
		others = "Vague: Connect to see its models\n"
		locked = "\nLocked: org/one (price unknown)"
	)
	for _, tt := range []struct {
		name   string
		conn   Connection
		offers Offers
		want   string
	}{
		{
			"no connection",
			Connection{},
			nil,
			"Made Up: org/one (free)\nZorp: org/one (" + price + "), org/three (price unknown)\n" + others + "Here: Looking for its models…" + locked,
		},
		{
			"the provider in use comes first, with what it lists", zorp,
			Offers{"zorp": {Models: []string{"org/one", "org/two", "org/new"}}, "here": {Models: []string{"tiny"}}},
			"Zorp: org/two (price unknown)*, org/one (" + price + "), org/new (price unknown)\nMade Up: org/one (free)\n" + others + "Here: tiny (free)" + locked,
		},
		{
			"the local server does not answer",
			Connection{},
			Offers{"here": {Err: errors.New("refused")}},
			"Made Up: org/one (free)\nZorp: org/one (" + price + "), org/three (price unknown)\n" + others + "Here: Not running at http://here" + locked,
		},
		{
			"the local server has nothing",
			Connection{},
			Offers{"here": {}},
			"Made Up: org/one (free)\nZorp: org/one (" + price + "), org/three (price unknown)\n" + others + "Here: It has no models yet" + locked,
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
	conn := Connection{ProviderID: "gone", Model: "org/one", Provider: scripted.New(nil), Manifest: &config.Manifest{}}
	want := []ModelOption{{ProviderID: "gone", Name: "org/one", Price: "price unknown", InUse: true}}
	for _, offers := range []Offers{nil, {"gone": {Err: errors.New("no list")}}, {"gone": {}}} {
		if got := ModelsInUse(conn, offers); !reflect.DeepEqual(got, want) {
			t.Errorf("ModelsInUse(%v) = %+v, want the model in use", offers, got)
		}
	}
	if got := groups(Settings{}, conn, nil); got != "gone: org/one (price unknown)*" {
		t.Errorf("a provider that the settings no longer have: %q", got)
	}
}
