package ui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/company"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

const (
	// pageWidth is the width of a settings page, and pageColumns how many characters
	// fit on a line of it.
	pageWidth   = 600
	pageColumns = 84

	clearWarning = "This address uses plain http, so others on the network can read your key and code."
)

// page is the content for v.at.
func (v *settingsView) page() fluidui.Element {
	var parts []fluidui.Element
	switch v.at.name {
	case addPage:
		parts = v.addProvider()
	case serverPage:
		parts = v.addServer()
	case rolesPage:
		parts = v.roles()
	default:
		if p, ok := state.FindProvider(v.found, v.at.provider); ok {
			parts = v.provider(p)
		}
	}
	return fluidui.FlexColumn(parts...).ID("settings-page").MaxWidth(fluidui.Px(pageWidth)).Gap(16).Padding(4, 16, 24, 2)
}

func heading(title string) fluidui.Element {
	return fluidui.Text(title).FontSize(14).Weight(600).Fluid()
}

func plain(text string) fluidui.Element {
	return fluidui.Text(breakLong(text, pageColumns)).FontSize(13).Muted().Fluid()
}

func warning(text string) fluidui.Element {
	return fluidui.Text(breakLong(text, pageColumns)).FontSize(13).Tone(fluidui.ToneWarning).Fluid()
}

func (v *settingsView) button(id, label string, variant fluidui.Variant, do func()) fluidui.Element {
	return fluidui.Button(label).ID(id).Variant(variant).Small().NoShrink().BindEnabled(v.ready).OnClick(do)
}

func buttons(all ...fluidui.Element) fluidui.Element {
	return fluidui.FlexRow(all...).Gap(8).Wrap().Fluid()
}

func (v *settingsView) textField(id string, field state.Field) fluidui.Element {
	input := fluidui.Input().ID(id).Placeholder(field.Default).AccessibleName(field.Label).Fluid().
		BindValue(v.input(field.ID, field.Value)).BindEnabled(v.ready)
	return fluidui.NewField(fluidui.FieldProps{Label: field.Label, Description: field.Help}, input).Fluid()
}

// keyField takes a key, and calls enter for the Enter key. It shows dots, and never the
// key that is saved.
func (v *settingsView) keyField(enter func()) fluidui.Element {
	key := v.input("key", "")
	key.MarkSecret()
	input := fluidui.Input().ID("settings-key").Placeholder("Paste a key").AccessibleName("Key").Fluid().BindValue(key).BindEnabled(v.ready).
		OnCommit(func(string) { enter() })
	input.Widget.Password = true
	return input
}

func (v *settingsView) typedKey() string { return strings.TrimSpace(v.input("key", "").Get()) }

// provider shows a provider: its key, its models and its settings.
func (v *settingsView) provider(p app.ProviderInfo) []fluidui.Element {
	where := p.ID + " · " + cmp.Or(p.Def.BaseURL, "no address")
	parts := []fluidui.Element{
		fluidui.FlexColumn(fluidui.Text(p.Title).FontSize(18).Weight(700).Fluid(), plain(where)).Gap(2).Fluid(),
	}
	if company.SentInClear(p.Def.BaseURL) {
		parts = append(parts, warning(clearWarning))
	}
	parts = append(parts, v.keySection(p)...)
	parts = append(parts, v.modelSection(p)...)
	switch {
	case p.Local:
	case p.Def.MuxonServer:
		parts = append(parts, fluidui.NewSeparator(), heading("Server"),
			plain("Your company's server decides which models you can use. Read them again after a change there."),
			buttons(
				v.button("settings-server-refresh", "Read the models again", fluidui.Outline, func() { v.refreshServer(p) }),
				v.button("settings-remove", "Disconnect", fluidui.Destructive, func() { v.remove(p) }),
			))
	default:
		parts = append(parts, v.settingsSection(p)...)
	}
	return parts
}

func (v *settingsView) keySection(p app.ProviderInfo) []fluidui.Element {
	connect := "Connect"
	if v.connected(p) {
		connect = "Connect again"
	}
	if p.Local {
		return []fluidui.Element{
			fluidui.NewSeparator(), heading("Connection"),
			plain("It runs on your own computer and needs no key. Set the environment variable OLLAMA_HOST to use another address."),
			buttons(v.button("settings-connect", connect, fluidui.Default, func() { v.connect(p) })),
		}
	}
	actions := []fluidui.Element{
		v.button("settings-connect", connect, fluidui.Default, func() { v.connect(p) }),
		v.button("settings-key-save", "Only save the key", fluidui.Outline, func() { v.saveKey(p) }),
	}
	if p.KeySaved {
		actions = append(actions, v.button("settings-key-remove", "Remove the saved key", fluidui.Outline, func() { v.removeKey(p) }))
	}
	return []fluidui.Element{
		fluidui.NewSeparator(), heading("Key"), plain(state.KeyDetails(p)),
		v.keyField(func() { v.connect(p) }), buttons(actions...),
		plain("Connect saves the key, checks it with one small request and uses the provider from then on. If the server asks for no key, type any text."),
	}
}

func (v *settingsView) modelSection(p app.ProviderInfo) []fluidui.Element {
	if !v.connected(p) {
		return nil
	}
	conn := v.connection()
	return []fluidui.Element{
		fluidui.NewSeparator(), heading("Model"),
		plain("muxon works with " + conn.Model + ". Price: " + cmp.Or(conn.ModelPrice(conn.Model), "unknown") + "."),
		v.modelBox("settings-model", "Another model", "Choose another model", "", v.modelNames(), func(name string) {
			if name != "" {
				v.useModel(name)
			}
		}),
		fluidui.Text("").BindText(v.modelNote).ID("settings-model-note").FontSize(13).Muted().Fluid(),
	}
}

// modelBox is a list of models that can be searched by any words of their names.
func (v *settingsView) modelBox(id, label, placeholder, chosen string, choices []state.Choice, pick func(value string)) fluidui.Element {
	return fluidui.NewCombobox(fluidui.ComboboxProps{
		Placeholder: placeholder,
		Options: fluidui.ComboboxOptions{
			Options: comboboxOptions(choices), Selected: chosen, ShowClear: true, EmptyText: "No model has these words in its name.",
			Filter: func(option fluidui.ComboboxOption, query string) bool {
				return state.MatchesWords(option.Text, query)
			},
		},
		OnChange: func(picked fluidui.ComboboxSelection) { pick(picked.Value) },
	}).ID(id).AccessibleName(label).Fluid().BindEnabled(v.ready)
}

func comboboxOptions(choices []state.Choice) []fluidui.ComboboxOption {
	options := make([]fluidui.ComboboxOption, len(choices))
	for i, choice := range choices {
		options[i] = fluidui.ComboboxOption{Value: choice.Value, Text: choice.Text}
	}
	return options
}

// modelNames are the other models that the provider in use offers.
func (v *settingsView) modelNames() []state.Choice {
	conn := v.connection()
	names := v.names
	if v.listedBy != conn.ProviderID {
		names = conn.KnownModels()
	}
	var choices []state.Choice
	seen := map[string]bool{"": true, conn.Model: true}
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		text := name
		if price := conn.ModelPrice(name); price != "" {
			text += " · " + price
		}
		choices = append(choices, state.Choice{Value: name, Text: text})
	}
	return choices
}

// settingChoices are the models that a field of the kind can name. A local model is
// known only while its server runs, so no setting can name one.
func (v *settingsView) settingChoices(kind state.FieldKind, chosen string) []state.Choice {
	conn, names, owner := v.connection(), v.listedNames(), ""
	if kind == state.ModelField {
		owner = v.at.provider
	}
	return state.ModelChoices(v.found, owner, conn, names, chosen)
}

func (v *settingsView) listedNames() []string {
	conn := v.connection()
	if p, ok := state.FindProvider(v.found, conn.ProviderID); !ok || p.Local || v.listedBy != conn.ProviderID {
		return nil
	}
	return v.names
}

func (v *settingsView) settingsSection(p app.ProviderInfo) []fluidui.Element {
	forget := v.button("settings-remove", "Remove the provider", fluidui.Destructive, func() { v.remove(p) })
	if p.Shipped {
		forget = v.button("settings-reset", "Back to muxon's settings", fluidui.Outline, func() { v.reset(p) })
	}
	parts := []fluidui.Element{fluidui.NewSeparator(), heading("Settings")}
	if p.Shipped {
		parts = append(parts, plain("An empty field uses what muxon ships, which it shows in gray."))
	}
	parts = append(parts, v.fields(p)...)
	return append(parts, buttons(v.button("settings-save", "Save the settings", fluidui.Default, func() { v.save(p) }), forget))
}

func fieldID(field state.Field) string { return "settings-field-" + field.ID }

func (v *settingsView) fields(p app.ProviderInfo) []fluidui.Element {
	var parts []fluidui.Element
	special := false
	for _, field := range state.ProviderFields(p) {
		if field.Special && !special {
			special = true
			parts = append(parts, heading("Only for some providers"))
		}
		parts = append(parts, v.field(field))
	}
	return parts
}

func (v *settingsView) field(field state.Field) fluidui.Element {
	value := v.input(field.ID, field.Value)
	var control fluidui.Element
	switch field.Kind {
	case state.TextField:
		return v.textField(fieldID(field), field)
	case state.ChoiceField:
		var options []fluidui.SelectOption
		for _, choice := range field.Choices {
			options = append(options, fluidui.SelectOption{Value: choice.Value, Label: choice.Text})
		}
		control = fluidui.Select().ID(fieldID(field)).Options(options).AccessibleName(field.Label).Fluid().BindValue(value).BindEnabled(v.ready)
	default:
		placeholder := cmp.Or(field.Default, "Let muxon choose")
		control = v.modelBox(fieldID(field), field.Label, placeholder, value.Get(), v.settingChoices(field.Kind, value.Get()), value.Set)
	}
	return fluidui.NewField(fluidui.FieldProps{Label: field.Label, Description: field.Help}, control).Fluid()
}

// values are the fields of the page as the user filled them in.
func (v *settingsView) values() map[string]string {
	values := map[string]string{}
	for id, value := range v.typed[v.at] {
		if id != "key" {
			values[id] = value.Get()
		}
	}
	return values
}

// newModels describes the models that values name and muxon does not know yet.
func (v *settingsView) newModels(values map[string]string) ([]config.ModelDef, error) {
	var chosen []string
	for _, value := range values {
		chosen = append(chosen, value)
	}
	return state.NewModels(v.found, v.connection(), v.listedNames(), chosen)
}

func (v *settingsView) save(p app.ProviderInfo) {
	at, values := v.at, v.values()
	def, err := state.ApplyFields(p.Own, values)
	if err != nil {
		v.fail(err)
		return
	}
	models, err := v.newModels(values)
	if err != nil {
		v.fail(err)
		return
	}
	v.run("", func(context.Context) error { return config.SaveProvider(p.ID, def, models...) }, func() string {
		v.forget(at)
		if v.connected(p) {
			return "Saved. Connect again to use the new settings in this chat."
		}
		return "Saved."
	})
}

func (v *settingsView) reset(p app.ProviderInfo) {
	at := v.at
	v.w.ask("Go back to muxon's settings?", "What you set for "+p.Title+" is deleted. Its key stays.",
		choice{label: "Keep my settings"},
		choice{label: "Delete my settings", variant: fluidui.Destructive, do: func() {
			v.run("", func(context.Context) error { return config.ResetProvider(p.ID) }, func() string {
				v.forget(at)
				return p.Title + " has the settings that muxon ships."
			})
		}})
}

func (v *settingsView) remove(p app.ProviderInfo) {
	at, text := v.at, "Its settings, its models and its saved key are deleted."
	if v.connected(p) {
		text += " This chat keeps using it until you connect another one."
	}
	v.w.ask("Remove "+p.Title+"?", text,
		choice{label: "Keep it"},
		choice{label: "Remove", variant: fluidui.Destructive, do: func() {
			v.run("", func(context.Context) error { return app.RemoveProvider(p.ID) }, func() string {
				v.forget(at)
				return "Removed " + p.Title + "."
			})
		}})
}

func (v *settingsView) saveKey(p app.ProviderInfo) {
	key, at := v.typedKey(), v.at
	if key == "" {
		v.fail(errors.New("paste a key first"))
		return
	}
	v.run("", func(context.Context) error { return app.SaveKey(p.ID, key) }, func() string {
		delete(v.typed[at], "key")
		return "The key is saved. muxon did not check it."
	})
}

func (v *settingsView) removeKey(p app.ProviderInfo) {
	v.w.ask("Remove the saved key?", "muxon deletes the key of "+p.Title+" from the keychain of your system.",
		choice{label: "Keep it"},
		choice{label: "Remove", variant: fluidui.Destructive, do: func() {
			v.run("", func(context.Context) error { return config.DeleteProviderKey(p.ID) }, func() string { return "The saved key is removed." })
		}})
}

// connect checks the provider and uses it, for the open chat too.
func (v *settingsView) connect(p app.ProviderInfo) {
	key, at, chat := v.typedKey(), v.at, v.w.chat
	opt := app.ConnectOptions{Version: v.w.opt.Version}
	if key == "" && !p.Local && p.KeyFrom == config.KeyNotFound {
		v.fail(errors.New("paste a key first"))
		return
	}
	if chat != nil {
		if chat.connecting != "" {
			v.fail(fmt.Errorf("muxon is still connecting to %s", chat.connecting))
			return
		}
		chat.connecting = p.Title
		chat.status.draw()
		opt.SessionID = chat.session.ID()
	}
	var made app.Connection
	v.run("Connecting to "+p.Title+"…", func(ctx context.Context) error {
		var err error
		made, err = app.ConnectProvider(ctx, p.ID, key, opt)
		v.w.ui.Post(func() {
			if chat != nil && v.w.chat == chat {
				chat.connecting = ""
				chat.status.draw()
			}
		})
		if err != nil {
			return fmt.Errorf("could not connect to %s: %w", p.Title, err)
		}
		return nil
	}, func() string {
		delete(v.typed[at], "key")
		v.names, v.listedBy = nil, ""
		if v.w.chat == chat {
			v.setConnection(made)
		}
		return state.ConnectedText(p, made.Model, v.found, chat != nil && v.w.chat == chat)
	})
}

func (v *settingsView) useModel(name string) {
	conn := v.connection()
	if err := conn.SetModel(name); err != nil {
		v.fail(err)
		return
	}
	v.setConnection(conn)
	v.run("", func(context.Context) error { conn.Remember(); return nil }, func() string {
		return "muxon now works with " + name + "."
	})
}

// listModels asks the provider that is shown for its models, if it is in use and was
// not asked yet, and offers them in the lists of the page.
func (v *settingsView) listModels() {
	p, ok := state.FindProvider(v.found, v.at.provider)
	if !ok || !v.connected(p) || v.listing || v.listedBy == p.ID {
		return
	}
	conn := v.connection()
	v.modelNote.Set("")
	if !conn.CanListModels() {
		v.modelNote.Set("muxon can't ask this provider for its models, so it shows the ones it knows.")
		return
	}
	v.listing = true
	v.modelNote.Set("Reading the models of " + p.Title + "…")
	v.work.Go(func() {
		list, err := conn.ListModels(v.ctx)
		v.w.ui.Post(func() {
			v.listing = false
			if now := v.connection(); now.ProviderID == conn.ProviderID {
				v.listed(now, list, err)
			}
		})
	})
}

func (v *settingsView) listed(conn app.Connection, list app.ModelList, err error) {
	if err == nil {
		err = conn.AddModels(list)
	}
	if err != nil {
		v.modelNote.Set(breakLong("The models could not be read, so these are the ones muxon knows: "+err.Error(), pageColumns))
		return
	}
	v.setConnection(conn)
	v.names, v.listedBy = conn.ChatModels(list), conn.ProviderID
	note := ""
	if hidden := len(list.NonChat()); hidden > 0 {
		note = fmt.Sprintf("Models that can't chat are not shown: %d.", hidden)
	}
	v.modelNote.Set(note)
	v.offerModels()
}

// offerModels puts the present models in the lists of the page and leaves the rest of
// it alone, because the user may be typing.
func (v *settingsView) offerModels() {
	offer := func(id string, choices []state.Choice) {
		if _, ok := v.w.ui.Lookup(id); ok {
			v.w.report("Show the models", v.w.ui.SetComboboxOptions(id, comboboxOptions(choices)))
		}
	}
	offer("settings-model", v.modelNames())
	for _, field := range state.ProviderFields(app.ProviderInfo{}) {
		if field.Kind == state.ModelField || field.Kind == state.AnyModelField {
			if value := v.typed[v.at][field.ID]; value != nil {
				offer(fieldID(field), v.settingChoices(field.Kind, value.Get()))
			}
		}
	}
}

// addProvider asks for a provider that muxon does not know.
func (v *settingsView) addProvider() []fluidui.Element {
	id := state.Field{ID: "id", Label: "Id", Help: "A short name without spaces, such as my-server. It can't be changed later."}
	parts := []fluidui.Element{
		fluidui.Text("Add a provider").FontSize(18).Weight(700).Fluid(),
		plain("Any server that speaks one of the protocols below works, on your computer or elsewhere."),
		v.textField(fieldID(id), id),
	}
	parts = append(parts, v.fields(app.ProviderInfo{})...)
	return append(parts, buttons(v.button("settings-save", "Add the provider", fluidui.Default, v.saveNew)))
}

func (v *settingsView) saveNew() {
	at, values := v.at, v.values()
	id := strings.TrimSpace(values["id"])
	def, err := state.ApplyFields(config.ProviderDef{}, values)
	if err != nil {
		v.fail(err)
		return
	}
	v.run("", func(context.Context) error { return app.AddProvider(id, def) }, func() string {
		v.forget(at)
		v.at = page{provider: id}
		return "Added. Paste its key and connect to use it."
	})
}

// addServer logs in to a company's muxon-server.
func (v *settingsView) addServer() []fluidui.Element {
	address := state.Field{ID: "address", Label: "Address", Default: "https://muxon.example.com"}
	name := state.Field{ID: "name", Label: "Name", Value: app.DefaultServer, Help: "Only matters if you use more than one server."}
	return []fluidui.Element{
		fluidui.Text("Connect a muxon-server").FontSize(18).Weight(700).Fluid(),
		plain("If your company runs a muxon-server, IT gives you its address and a key. New chats then start with its models."),
		v.textField(fieldID(address), address),
		fluidui.NewField(fluidui.FieldProps{Label: "Key"}, v.keyField(v.connectServer)).Fluid(),
		v.textField(fieldID(name), name),
		buttons(v.button("settings-server-connect", "Connect", fluidui.Default, v.connectServer)),
	}
}

func (v *settingsView) connectServer() {
	at, values, key := v.at, v.values(), v.typedKey()
	name := strings.TrimSpace(values["name"])
	base, err := company.BaseURL(values["address"])
	if err == nil && key == "" {
		err = errors.New("paste the key that IT gave you")
	}
	if err != nil {
		v.fail(err)
		return
	}
	connect := func() {
		v.run("Connecting to "+base+"…", func(ctx context.Context) error {
			_, err := app.ConnectServer(ctx, name, base, key)
			return err
		}, func() string {
			v.forget(at)
			v.at = page{provider: name}
			said := "Logged in to " + base + ". New chats start with its models."
			if v.w.chat != nil {
				said += " To use it in this chat too, choose Connect."
			}
			return said
		})
	}
	if !company.SentInClear(base) {
		connect()
		return
	}
	v.w.ask("Send the key without protection?", clearWarning,
		choice{label: "Don't connect"},
		choice{label: "Connect anyway", variant: fluidui.Destructive, do: connect})
}

func (v *settingsView) refreshServer(p app.ProviderInfo) {
	count := 0
	v.run("Reading the models of "+p.Title+"…", func(ctx context.Context) error {
		_, models, err := app.RefreshServer(ctx, p.ID)
		count = len(models)
		return err
	}, func() string {
		v.names, v.listedBy = nil, ""
		return fmt.Sprintf("The server allows %d models. New chats start with the first one.", count)
	})
}

// roles are the models that catalog.json chooses for every provider.
func (v *settingsView) roles() []fluidui.Element {
	worker := state.Field{ID: "worker", Label: "Model of new chats", Help: "Empty means the last one you used.", Kind: state.AnyModelField, Value: v.found.Worker}
	escalated := state.Field{ID: "escalated", Label: "Stronger model", Help: "It takes over when a model is stuck. Empty means the one that is set for the provider.", Kind: state.AnyModelField, Value: v.found.Escalated}
	return []fluidui.Element{
		fluidui.Text("Models for all providers").FontSize(18).Weight(700).Fluid(),
		v.field(worker), v.field(escalated),
		buttons(v.button("settings-save", "Save the models", fluidui.Default, v.saveRoles)),
		fluidui.NewSeparator(),
		plain("Prices and limits of single models are in " + v.found.Path + "."),
		buttons(v.button("settings-reveal", "Show the file", fluidui.Outline, func() {
			go func() { v.w.report("Show the file", v.w.showFile(v.found.Path)) }()
		})),
	}
}

func (v *settingsView) saveRoles() {
	at, values := v.at, v.values()
	models, err := v.newModels(values)
	if err != nil {
		v.fail(err)
		return
	}
	v.run("", func(context.Context) error { return config.SaveRoles(values["worker"], values["escalated"], models...) }, func() string {
		v.forget(at)
		return "Saved. New chats use these models."
	})
}
