package app

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

// ModelOrder is how a list of models is sorted. The zero value is [UsualOrder].
type ModelOrder string

// The orders of a list of models.
const (
	// UsualOrder keeps the models of a provider together, those of the one in use first.
	UsualOrder  ModelOrder = "usual"
	OrderByName ModelOrder = "name"
	// OrderByCost puts the lowest price for input tokens first, and then the lowest one for
	// output tokens. Models whose price nobody states come last.
	OrderByCost ModelOrder = "cost"
)

// ModelOrders are the orders that the user can choose.
var ModelOrders = []ModelOrder{UsualOrder, OrderByName, OrderByCost}

// ParseModelOrder returns the order with that name.
func ParseModelOrder(name string) (ModelOrder, error) {
	if order := ModelOrder(name); slices.Contains(ModelOrders, order) {
		return order, nil
	}
	names := make([]string, len(ModelOrders))
	for i, order := range ModelOrders {
		names[i] = string(order)
	}
	return UsualOrder, fmt.Errorf("unknown order %q, use one of: %s", name, strings.Join(names, ", "))
}

// Sorts reports whether the order sorts the models of all providers together.
func (o ModelOrder) Sorts() bool { return o == OrderByName || o == OrderByCost }

// Next returns the order after o, and the first one after the last.
func (o ModelOrder) Next() ModelOrder {
	return ModelOrders[(max(0, slices.Index(ModelOrders, o))+1)%len(ModelOrders)]
}

// Label is the order in words.
func (o ModelOrder) Label() string {
	switch o {
	case OrderByName:
		return "Sort by name"
	case OrderByCost:
		return "Sort by token cost"
	default:
		return "Usual order"
	}
}

// SortOptions returns the models in that order. Models that need a key come after those that
// are ready.
func SortOptions(options []ModelOption, order ModelOrder) []ModelOption {
	if !order.Sorts() {
		return options
	}
	sorted := slices.Clone(options)
	slices.SortStableFunc(sorted, func(a, b ModelOption) int {
		byCost := 0
		if order == OrderByCost {
			byCost = a.cost.compare(b.cost)
		}
		return cmp.Or(
			falseFirst(a.NeedsKey, b.NeedsKey),
			falseFirst(a.Name == "", b.Name == ""),
			byCost,
			cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)),
		)
	})
	return sorted
}

func falseFirst(a, b bool) int {
	switch {
	case a == b:
		return 0
	case b:
		return -1
	default:
		return 1
	}
}

// modelCost is what a million tokens cost. Its zero value is an unknown price.
type modelCost struct {
	known         bool
	input, output float64
}

// costOf returns the price that [priceOf] describes.
func costOf(md *config.ModelDef) modelCost {
	switch {
	case md.PlanPays, md.Free:
		return modelCost{known: true}
	case md.InputPerM > 0 || md.OutputPerM > 0:
		return modelCost{known: true, input: md.InputPerM, output: md.OutputPerM}
	default:
		return modelCost{}
	}
}

func (c modelCost) compare(other modelCost) int {
	in, out := c.rank()
	otherIn, otherOut := other.rank()
	return cmp.Or(cmp.Compare(in, otherIn), cmp.Compare(out, otherOut))
}

func (c modelCost) rank() (input, output float64) {
	if !c.known {
		return math.Inf(1), math.Inf(1)
	}
	return c.input, c.output
}
