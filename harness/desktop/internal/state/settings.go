package state

import (
	"cmp"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

// FieldKind says how the user fills in a [Field].
type FieldKind int

// The kinds of fields.
const (
	TextField FieldKind = iota
	// ChoiceField takes one of [Field].Choices.
	ChoiceField
	// ModelField takes a model of the provider, and AnyModelField one of any provider.
	ModelField
	AnyModelField
)

// Choice is a value that the user can pick, and its text.
type Choice struct{ Value, Text string }

// Field is a setting of a provider, as text.
type Field struct {
	ID, Label, Help string
	Kind            FieldKind
	// Value is what the user set, and Default what applies while it is empty.
	Value, Default string
	Choices        []Choice
	// Special marks a setting that few providers need.
	Special bool

	get func(config.ProviderDef) string
	set func(*config.ProviderDef, string) error
}

// apiNames are the texts for [config.ProviderAPIs]. Another one is shown as it is.
var apiNames = map[string]string{
	"openai_chat": "OpenAI chat completions", "openai_responses": "OpenAI Responses",
	"anthropic_messages": "Anthropic Messages", "ollama_chat": "Ollama",
	"llama_cpp": "Model files with llama.cpp",
}

var providerFields = []Field{
	text("title", "Name", "Shown in lists instead of the id.", func(d *config.ProviderDef) *string { return &d.Title }),
	text("base_url", "Address", "Where muxon sends requests, such as https://api.example.com/v1.", func(d *config.ProviderDef) *string { return &d.BaseURL }),
	{
		ID: "api", Label: "Protocol", Help: "The API that the address speaks.", Kind: ChoiceField,
		get: func(d config.ProviderDef) string { return d.API },
		set: func(d *config.ProviderDef, value string) error { d.API = value; return nil },
	},
	text("api_key_env", "Key variable", "The name of an environment variable that can hold the key. It comes before a saved key.", func(d *config.ProviderDef) *string { return &d.APIKeyEnv }),
	model("default_model", "First model", "New connections start with it.", ModelField, func(d *config.ProviderDef) *string { return &d.DefaultModel }),
	model("escalated_model", "Stronger model", "It takes over when the model is stuck.", AnyModelField, func(d *config.ProviderDef) *string { return &d.EscalatedModel }),
	special(Field{
		ID: "responses_models", Label: "Models that speak OpenAI Responses", Help: "Their names, with commas between them. A * matches part of a name. They add to the ones muxon knows.",
		get: func(d config.ProviderDef) string { return strings.Join(d.ResponsesModels, ", ") },
		set: func(d *config.ProviderDef, value string) error {
			d.ResponsesModels = strings.FieldsFunc(value, func(r rune) bool { return r == ',' || unicode.IsSpace(r) })
			return nil
		},
	}),
	special(text("responses_url", "Address of OpenAI Responses", "Only if it is not the address above followed by /responses.", func(d *config.ProviderDef) *string { return &d.ResponsesURL })),
	special(text("session_header", "Session header", "The HTTP header in which the provider wants a session id.", func(d *config.ProviderDef) *string { return &d.SessionHeader })),
	special(text("free_note", "Note for free models", "What limits the models that cost nothing. It stands beside their price.", func(d *config.ProviderDef) *string { return &d.FreeNote })),
	special(text("logo", "Logo", "The path of an SVG, PNG, JPEG or GIF file, or the name of a logo that muxon ships.", func(d *config.ProviderDef) *string { return &d.Logo })),
	special(Field{
		ID: "order", Label: "Position in lists", Help: "A number. The lowest comes first.",
		get: func(d config.ProviderDef) string {
			if d.Order == 0 {
				return ""
			}
			return strconv.Itoa(d.Order)
		},
		set: func(d *config.ProviderDef, value string) error {
			order, err := strconv.Atoi(cmp.Or(value, "0"))
			if err != nil {
				return errors.New("the position in lists must be a whole number")
			}
			d.Order = order
			return nil
		},
	}),
}

func text(id, label, help string, at func(*config.ProviderDef) *string) Field {
	return Field{
		ID: id, Label: label, Help: help,
		get: func(d config.ProviderDef) string { return *at(&d) },
		set: func(d *config.ProviderDef, value string) error { *at(d) = value; return nil },
	}
}

func model(id, label, help string, kind FieldKind, at func(*config.ProviderDef) *string) Field {
	field := text(id, label, help, at)
	field.Kind = kind
	return field
}

func special(field Field) Field {
	field.Special = true
	return field
}

// ProviderFields are the settings of p that the user can change. A zero p has those of
// a new provider.
func ProviderFields(p app.ProviderInfo) []Field {
	fields := slices.Clone(providerFields)
	for i := range fields {
		field := &fields[i]
		field.Value, field.Default = field.get(p.Own), field.get(p.Defaults)
		if field.Kind != ChoiceField {
			continue
		}
		field.Value = cmp.Or(field.Value, field.Default, config.ProviderAPIs[0])
		for _, api := range config.ProviderAPIs {
			field.Choices = append(field.Choices, Choice{Value: api, Text: cmp.Or(apiNames[api], api)})
		}
		if !slices.ContainsFunc(field.Choices, func(c Choice) bool { return c.Value == field.Value }) {
			field.Choices = append(field.Choices, Choice{Value: field.Value, Text: field.Value})
		}
	}
	return fields
}

// ApplyFields returns own with the values that the user filled in, by the ID of the
// field.
func ApplyFields(own config.ProviderDef, values map[string]string) (config.ProviderDef, error) {
	for _, field := range providerFields {
		if err := field.set(&own, strings.TrimSpace(values[field.ID])); err != nil {
			return own, err
		}
	}
	return own, nil
}

// Where says where muxon sends the requests for p.
func Where(p app.ProviderInfo) string {
	switch {
	case p.Def.BaseURL != "":
		return p.Def.BaseURL
	case p.RunsFiles():
		return "runs in muxon"
	default:
		return "no address"
	}
}

// KeyShort says in a few words whether p has a key.
func KeyShort(p app.ProviderInfo) (string, Tone) {
	switch {
	case p.Local:
		return "No key needed", Plain
	case p.SignedIn:
		return "Signed in", Good
	case p.KeyFrom != config.KeyNotFound:
		return "Key found", Good
	case p.KeyErr != nil:
		return "Key can't be read", Bad
	case p.CanSignIn():
		return "Needs a sign-in or a key", Plain
	default:
		return "Needs a key", Plain
	}
}

// SignInDetails says whether the user is signed in to p, and what a sign-in does.
func SignInDetails(p app.ProviderInfo) string {
	switch {
	case p.SignedIn && p.Account != "":
		return "You are signed in as " + p.Account + "."
	case p.SignedIn:
		return "You are signed in."
	case p.Def.SignIn.GivesKey():
		return "Your browser opens, and " + p.Title + " gives muxon a key of its own, which replaces the saved one."
	case p.Def.SignIn.Plan:
		return "Your browser opens. muxon then uses the plan of your account in place of a key."
	default:
		return "Your browser opens. muxon then uses your account in place of a key."
	}
}

// KeyDetails says where the key of p is. It never contains any part of the key.
func KeyDetails(p app.ProviderInfo) string {
	if p.KeyErr != nil {
		return keyPlace(p) + " One place could not be read: " + p.KeyErr.Error()
	}
	return keyPlace(p)
}

func keyPlace(p app.ProviderInfo) string {
	if p.SignedIn {
		return "muxon uses your sign-in, not a key. A key that you connect or save here ends the sign-in."
	}
	switch p.KeyFrom {
	case config.KeyInEnv:
		if p.KeySaved {
			return "muxon uses the key in the environment variable " + p.Def.APIKeyEnv + ". It comes before the saved key."
		}
		return "muxon uses the key in the environment variable " + p.Def.APIKeyEnv + "."
	case config.KeyInKeyring:
		return "The key is saved in the keychain of your system."
	case config.KeyInOpenCode:
		return "muxon uses the key that OpenCode has saved."
	default:
		return "muxon has no key for this provider."
	}
}

// ConnectedText says after a connection which sessions use p, and from when.
func ConnectedText(p app.ProviderInfo, model string, found app.Settings, start Start) string {
	said := "Connected to " + p.Title
	if model != "" {
		said += " with " + model
	}
	said += "."
	switch start {
	case Now:
		said += " This chat uses it from now on."
	case NextGoal:
		said += " This chat uses it from the next goal on. The running goal keeps its model."
	}
	if found.Next == p.ID {
		return said + " New chats start with it."
	}
	if next, ok := FindProvider(found, found.Next); ok {
		said += " New chats still start with " + next.Title + ", because a model of it is chosen for all providers."
	}
	return said
}

// FindProvider returns the provider with that id.
func FindProvider(found app.Settings, id string) (app.ProviderInfo, bool) {
	i := slices.IndexFunc(found.Providers, func(p app.ProviderInfo) bool { return p.ID == id })
	if i < 0 {
		return app.ProviderInfo{}, false
	}
	return found.Providers[i], true
}

// ModelChoices are the models that a setting can name, by id: those that muxon knows,
// and those with the names that conn's provider listed. An empty provider allows all.
// chosen stays a choice even if muxon does not know it.
func ModelChoices(found app.Settings, provider string, conn app.Connection, names []string, chosen string) []Choice {
	var choices []Choice
	known := map[string]bool{}
	add := func(id, name, owner string) {
		if id == "" || known[id] || provider != "" && owner != provider {
			return
		}
		known[id] = true
		if p, ok := FindProvider(found, owner); ok && provider == "" {
			name += " · " + p.Title
		}
		choices = append(choices, Choice{Value: id, Text: name})
	}
	for _, md := range found.Models {
		if !md.Gone || md.ID == chosen {
			add(md.ID, md.Model, md.Provider)
		}
	}
	for _, name := range names {
		if !slices.ContainsFunc(found.Models, func(md config.ModelDef) bool { return md.Provider == conn.ProviderID && md.Model == name }) {
			add(ListedModelID(conn, name), name, conn.ProviderID)
		}
	}
	if chosen != "" && !known[chosen] {
		choices = append(choices, Choice{Value: chosen, Text: chosen + " (unknown)"})
	}
	return choices
}

// MatchesWords reports whether text contains every word of query.
func MatchesWords(text, query string) bool {
	text = strings.ToLower(text)
	return !slices.ContainsFunc(strings.Fields(strings.ToLower(query)), func(word string) bool { return !strings.Contains(text, word) })
}

// ListedModelID is the id for a model that muxon knows only from the list of conn's
// provider.
func ListedModelID(conn app.Connection, name string) string { return conn.ProviderID + "/" + name }

// NewModels describes the chosen ids that muxon knows only from the list of conn's
// provider, so that they can be saved.
func NewModels(found app.Settings, conn app.Connection, names, chosen []string) ([]config.ModelDef, error) {
	var models []config.ModelDef
	for _, name := range names {
		id := ListedModelID(conn, name)
		if !slices.Contains(chosen, id) || slices.ContainsFunc(found.Models, func(md config.ModelDef) bool { return md.ID == id }) {
			continue
		}
		md, err := conn.ModelDef(name)
		if err != nil {
			return nil, err
		}
		md.ID = id
		models = append(models, md)
	}
	return models, nil
}
