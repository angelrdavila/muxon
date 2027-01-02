package app

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

// sortable are models of a provider with every kind of price, of a local one without prices,
// of one that is not asked yet, and of one that needs a key.
func sortable() []ModelOption {
	found := Settings{
		Models: []config.ModelDef{
			{Provider: "zorp", Model: "mid", InputPerM: 1, OutputPerM: 9},
			{Provider: "zorp", Model: "Ten", InputPerM: 10, OutputPerM: 10},
			{Provider: "zorp", Model: "mid-cheap", InputPerM: 1, OutputPerM: 2},
			{Provider: "zorp", Model: "vague"},
			{Provider: "zorp", Model: "gift", Free: true, PriceNote: "for now"},
			{Provider: "zorp", Model: "planned", InputPerM: 99, PlanPays: true},
			{Provider: "locked", Model: "aaa", InputPerM: 0.01, OutputPerM: 0.01},
		},
		Providers: []ProviderInfo{
			ready("zorp", "Zorp", config.KeyInEnv, false),
			ready("unasked", "Unasked", config.KeyInEnv, false),
			ready("here", "Here", config.KeyNotFound, true),
			ready("locked", "Locked", config.KeyNotFound, false),
		},
	}
	var options []ModelOption
	for _, group := range ModelGroups(found, Connection{}, Offers{"here": {Models: []string{"tiny"}}}) {
		options = append(options, group.Models...)
	}
	return options
}

func modelNames(options []ModelOption) string {
	var out []string
	for _, option := range options {
		out = append(out, option.Name)
	}
	return strings.Join(out, " ")
}

func TestFilterOptionsInOrder(t *testing.T) {
	const usual = "mid Ten mid-cheap vague gift planned  tiny aaa"
	for _, tt := range []struct {
		name, query string
		order       ModelOrder
		want        string
	}{
		{"usual", "", UsualOrder, usual},
		{"zero value", "", "", usual},
		{"name", "", OrderByName, "gift mid mid-cheap planned Ten tiny vague  aaa"},
		{"cost", "", OrderByCost, "gift planned tiny mid-cheap mid Ten vague  aaa"},
		{"the exact name stays first", "mid", OrderByCost, "mid mid-cheap"},
		{"the name of the provider counts like the one of the model", "z", OrderByCost, "gift planned mid-cheap mid Ten vague"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			options := sortable()
			if got := modelNames(FilterOptions(options, tt.query, tt.order)); got != tt.want {
				t.Errorf("got  %q\nwant %q", got, tt.want)
			}
			if got := modelNames(options); got != usual {
				t.Errorf("sorting changed the list itself to %q", got)
			}
		})
	}
}

func TestModelOrders(t *testing.T) {
	at, seen := ModelOrder(""), map[ModelOrder]bool{}
	for range ModelOrders {
		at = at.Next()
		seen[at] = true
		if got, err := ParseModelOrder(string(at)); err != nil || got != at {
			t.Errorf("ParseModelOrder(%q) = %q, %v", at, got, err)
		}
	}
	if len(seen) != len(ModelOrders) || at != UsualOrder {
		t.Errorf("Next goes through %v and ends at %q", seen, at)
	}
	if _, err := ParseModelOrder("size"); err == nil || !strings.Contains(err.Error(), "usual, name, cost") {
		t.Errorf("an unknown order gives %v", err)
	}
}
