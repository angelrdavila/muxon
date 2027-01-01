package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
)

// addingModels is the work of adding models to a provider, which may download them. It goes
// on while the user does something else. Its fields belong to the UI thread.
type addingModels struct {
	busy, idle *fluidui.Property[bool]
	note       *fluidui.Property[string]
	stop       context.CancelFunc
	// choices are the models of the last link, of which the user must pick one for the
	// provider with the id choosing.
	choices  *app.ModelChoices
	choosing string
}

func newAddingModels() *addingModels {
	return &addingModels{busy: fluidui.NewProperty(false), idle: fluidui.NewProperty(true), note: fluidui.NewProperty(""), stop: func() {}}
}

func (a *addingModels) working(on bool) {
	a.busy.Set(on)
	a.idle.Set(!on)
}

const sourceField = "source"

// filesSection shows what the user added to p, and adds more.
func (v *settingsView) filesSection(p app.ProviderInfo) []fluidui.Element {
	add := func(source string) { v.addModels(p, source) }
	typed := func() { add(v.input(sourceField, "").Get()) }
	source := fluidui.Input().ID("settings-source").Placeholder("https://… or a path").AccessibleName("Model to add").Fluid().
		BindValue(v.input(sourceField, "")).BindEnabled(v.adding.idle).OnCommit(func(string) { typed() })
	button := func(id, label string, variant fluidui.Variant, do func()) fluidui.Element {
		return fluidui.Button(label).ID(id).Variant(variant).Small().NoShrink().BindEnabled(v.adding.idle).OnClick(do)
	}
	parts := []fluidui.Element{
		fluidui.NewSeparator(), heading("Add a model"),
		plain("Enter " + app.SourceHint + ". muxon downloads what a link has, and installs " + p.Title + " if it is missing. Your own files stay where they are."),
		source,
		buttons(
			button("settings-source-add", "Add", fluidui.Default, typed),
			button("settings-source-file", "Choose a file…", fluidui.Outline, func() { v.chooseModel(p, false) }),
			button("settings-source-folder", "Choose a folder…", fluidui.Outline, func() { v.chooseModel(p, true) }),
		),
		fluidui.FlexRow(
			fluidui.Text("").BindText(v.adding.note).ID("settings-source-note").FontSize(13).Grow(1).Basis(fluidui.Px(0)),
			fluidui.Button("Stop").ID("settings-source-stop").AccessibleName("Stop adding the model").Variant(fluidui.Outline).Small().NoShrink().OnClick(func() { v.adding.stop() }),
		).Fluid().Gap(8).Align(fluidui.AlignCenter).BindVisible(v.adding.busy),
	}
	if choices := v.adding.choices; choices != nil && v.adding.choosing == p.ID {
		parts = append(parts, heading("Choose a model"), plain("A larger file answers better and needs more memory."))
		for i, c := range choices.Choices {
			parts = append(parts, modelRow(app.ChoiceText(c), "",
				button(fmt.Sprintf("settings-choice-%d", i), "Download", fluidui.Outline, func() { add(c.Source) })))
		}
	}
	if len(p.Added) > 0 {
		parts = append(parts, fluidui.NewSeparator(), heading("Added"))
	}
	for i, entry := range p.Added {
		remove := v.button(fmt.Sprintf("settings-added-%d", i), "Remove", fluidui.Outline, func() { v.removeModels(p, entry) })
		parts = append(parts, modelRow(entry.Name, entry.Text, remove))
		if entry.Problem != "" {
			parts = append(parts, warning("Not usable: "+entry.Problem))
		}
	}
	return parts
}

// modelRow has a name, what there is to know about it, and a button.
func modelRow(name, about string, action fluidui.Element) fluidui.Element {
	const columns = 64
	texts := []fluidui.Element{fluidui.Text(breakLong(name, columns)).FontSize(13).Weight(500).Fluid()}
	if about != "" {
		texts = append(texts, fluidui.Text(breakLong(about, columns)).FontSize(13).Muted().Fluid())
	}
	return fluidui.FlexRow(fluidui.FlexColumn(texts...).Grow(1).Basis(fluidui.Px(0)).Gap(2), action).Fluid().Gap(8).Align(fluidui.AlignCenter)
}

func (v *settingsView) chooseModel(p app.ProviderInfo, folder bool) {
	go func() {
		path, err := v.w.pickModel(folder)
		v.w.ui.Post(func() {
			switch {
			case err != nil:
				v.fail(err)
			case path != "":
				v.addModels(p, path)
			}
		})
	}()
}

// addModels adds the models at source to p, and then uses them unless the user chose another
// model meanwhile.
func (v *settingsView) addModels(p app.ProviderInfo, source string) {
	a := v.adding
	source = strings.TrimSpace(source)
	if a.busy.Get() {
		return
	}
	if source == "" {
		v.fail(errors.New("paste a link, a path or an address first"))
		return
	}
	ctx, stop := context.WithCancel(v.ctx)
	a.stop, a.choices = stop, nil
	a.note.Set("Adding " + breakLong(source, pageColumns) + "…")
	a.working(true)
	v.say("", state.Plain)
	before := v.connection()
	v.work.Go(func() {
		defer stop()
		added, err := app.AddModels(ctx, p.ID, source, func(text string) {
			v.w.ui.Post(func() { a.note.Set(breakLong(text, pageColumns)) })
		})
		if ctx.Err() != nil {
			err = context.Canceled
		}
		v.w.ui.Post(func() {
			a.working(false)
			now := v.connection()
			v.finishAdding(p, added, err, now.ProviderID == before.ProviderID && now.Model == before.Model)
		})
	})
}

func (v *settingsView) finishAdding(p app.ProviderInfo, added app.AddedModels, err error, unchanged bool) {
	if choices, ok := errors.AsType[*app.ModelChoices](err); ok {
		v.adding.choices, v.adding.choosing = choices, p.ID
		v.say(fmt.Sprintf("The link has %d models. Choose one below.", len(choices.Choices)), state.Plain)
		v.follow()
		return
	}
	if errors.Is(err, context.Canceled) {
		v.say("Stopped. Add the same link again to go on with the download.", state.Plain)
		v.follow()
		return
	}
	if err != nil {
		v.fail(fmt.Errorf("could not add the model: %w", err))
		v.follow()
		return
	}
	delete(v.typed[page{provider: p.ID}], sourceField)
	delete(v.offers, p.ID)
	if unchanged && v.ready.Get() {
		if work, said, err := v.connecting(p, "", added.Only()); err == nil {
			v.run(added.String()+" Connecting…", work, func() string { return added.String() + " " + said() })
			return
		}
	}
	v.say(added.String()+" Choose Connect to use it.", state.Good)
	v.load(nil, func(_, loadErr error) {
		if loadErr != nil {
			v.fail(loadErr)
		}
		v.follow()
	})
}

func (v *settingsView) removeModels(p app.ProviderInfo, entry app.AddedEntry) {
	remove := func() {
		var said string
		v.run("", func(context.Context) (err error) {
			said, err = app.RemoveModels(p.ID, entry.Name)
			return err
		}, func() string {
			delete(v.offers, p.ID)
			return said
		})
	}
	if !entry.Downloaded {
		remove()
		return
	}
	v.w.ask("Delete "+entry.Name+"?", "muxon downloaded this model and deletes its files, "+app.Size(entry.Size)+". You can download it again.",
		choice{label: "Keep it"},
		choice{label: "Delete", variant: fluidui.Destructive, do: remove})
}
