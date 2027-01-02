package state

import (
	"fmt"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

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
		{"another model while it runs", started, on("zorp", "org/two"), "", "org/one | org/one · then org/two | free"},
		{"the same name at another provider while it runs", started, on("lan", "org/one"), "", "org/one | org/one · then org/one of lan | free"},
		{"a stronger model while it runs", stronger, on("zorp", "org/one"), "", "org/big | org/big · then org/one | unknown"},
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
			if next := strings.Contains(use.Label(), " · then "); strings.Contains(use.Sentence(), "next goal") != next {
				t.Errorf("the settings say %q, and the picker %q", use.Sentence(), use.Label())
			}
		})
	}
}
