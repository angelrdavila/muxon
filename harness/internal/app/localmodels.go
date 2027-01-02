package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/llamacpp"
	"github.com/angelrdavila/muxon/harness/internal/router"
)

// ErrNoModels says that a provider runs the models that the user adds, and has none yet.
var ErrNoModels = errors.New("no models yet; add one with: muxon models add <link, file, folder or address of a server>")

// SourceHint says what [AddModels] takes.
const SourceHint = "a link to a GGUF model or its page, a file, a folder, or the address of a running server"

// reportEvery limits how often a download tells how far it is.
const reportEvery = 200 * time.Millisecond

// RunsFiles reports whether muxon runs the models of the provider from files that the user
// adds with [AddModels].
func (c ProviderChoice) RunsFiles() bool { return router.RunsFiles(c.Def) }

// FileProvider returns the first provider that takes models from [AddModels].
func FileProvider() (ProviderChoice, error) {
	for _, c := range ProviderChoices() {
		if c.RunsFiles() {
			return c, nil
		}
	}
	return ProviderChoice{}, errors.New("no provider runs model files")
}

func fileEngine(providerID string) (*llamacpp.Engine, error) {
	choice, ok := FindProvider(providerID)
	if !ok {
		return nil, fmt.Errorf("unknown provider %q", providerID)
	}
	if !choice.RunsFiles() {
		return nil, fmt.Errorf("%s does not run model files, so nothing can be added to it here", choice.Title)
	}
	return llamacpp.For(choice.ID), nil
}

// AddedModels is what [AddModels] added.
type AddedModels struct{ llamacpp.Added }

// Only is the model that was added, or "" if there are more or a server has them.
func (a AddedModels) Only() string {
	if len(a.Models) != 1 {
		return ""
	}
	return a.Models[0]
}

// String says what was added.
func (a AddedModels) String() string {
	switch {
	case a.Address != "":
		return "muxon uses the models of the server at " + a.Address + "."
	case len(a.Models) == 1:
		return "Added " + a.Models[0] + "."
	default:
		return fmt.Sprintf("Added %d models: %s.", len(a.Models), strings.Join(a.Models, ", "))
	}
}

// ModelChoices is the error of [AddModels] for a source with several models. The user picks
// one, and its Source goes to AddModels again.
type ModelChoices = llamacpp.ChoiceError

// ModelChoice is one of [ModelChoices].
type ModelChoice = llamacpp.Choice

// ChoiceText describes a choice for people.
func ChoiceText(c ModelChoice) string {
	if c.Size == 0 {
		return c.Name
	}
	return c.Name + " · " + Size(c.Size)
}

// AddModels adds models to a provider for which [ProviderChoice.RunsFiles] is true, and
// downloads what is missing. source is what [SourceHint] says. report gets a text about a
// download now and then, from one goroutine at a time.
func AddModels(ctx context.Context, providerID, source string, report func(text string)) (AddedModels, error) {
	engine, err := fileEngine(providerID)
	if err != nil {
		return AddedModels{}, err
	}
	added, err := engine.Add(ctx, source, reportProgress(report))
	return AddedModels{added}, err
}

// reportProgress returns a function that passes on how far a download is as a text, but not
// every time.
func reportProgress(report func(text string)) func(llamacpp.Progress) {
	var last time.Time
	return func(p llamacpp.Progress) {
		if now := time.Now(); p.Done == p.Total || now.Sub(last) >= reportEvery {
			last = now
			report(progressText(p))
		}
	}
}

func progressText(p llamacpp.Progress) string {
	if p.Total <= 0 {
		return fmt.Sprintf("Downloading %s: %s", p.Name, Size(p.Done))
	}
	return fmt.Sprintf("Downloading %s: %s of %s (%d%%)", p.Name, Size(p.Done), Size(p.Total), p.Done*100/p.Total)
}

// RemoveModels takes back what the user added. It deletes the files only if muxon
// downloaded them. name is an [AddedEntry.Name] or the name of a model.
func RemoveModels(providerID, name string) (said string, err error) {
	engine, err := fileEngine(providerID)
	if err != nil {
		return "", err
	}
	removed, err := engine.Remove(name)
	if err != nil {
		return "", err
	}
	if removed.Deleted {
		return "Deleted " + removed.Name + ", which had " + Size(removed.Freed) + ".", nil
	}
	return "muxon no longer uses " + removed.Name + ". Nothing was deleted there.", nil
}

// AddedEntry is something that the user added to a provider.
type AddedEntry struct {
	llamacpp.Entry
	// Text describes it, and Problem says what muxon can't use of it.
	Text, Problem string
}

// AddedTo lists what the user added to a provider for which [ProviderChoice.RunsFiles] is
// true.
func AddedTo(providerID string) ([]AddedEntry, error) {
	engine, err := fileEngine(providerID)
	if err != nil {
		return nil, err
	}
	inventory, err := engine.Inventory()
	if err != nil {
		return nil, err
	}
	var out []AddedEntry
	for _, entry := range inventory.Entries {
		added := AddedEntry{Entry: entry, Text: entryText(entry)}
		if entry.Err != nil {
			added.Problem = entry.Err.Error()
		}
		out = append(out, added)
	}
	return out, nil
}

func entryText(e llamacpp.Entry) string {
	switch {
	case e.Address:
		return "a running server, which muxon uses instead of the models here"
	case e.Downloaded:
		return Size(e.Size) + ", downloaded by muxon"
	case len(e.Models) == 0:
		return "no models"
	default:
		return fmt.Sprintf("%s, %s", plural(len(e.Models), "model", "models"), Size(e.Size))
	}
}

// StopServers stops the servers that muxon started for local models. Every interface calls it
// before it ends.
func StopServers() { llamacpp.StopAll() }
