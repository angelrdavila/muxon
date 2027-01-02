package state

import (
	"cmp"

	"github.com/angelrdavila/muxon/harness/internal/app"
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

// Label is the text of the model picker: the model that works now, and the one of the next
// goal if that is another one.
func (m ModelInUse) Label() string {
	switch {
	case m.Connecting != "":
		return m.Status()
	case m.Name == "":
		return "Choose a model"
	case m.Next != "":
		return m.Name + " · then " + m.Next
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
