package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/anthropic"
	"github.com/angelrdavila/muxon/harness/internal/provider/openai"
	"github.com/angelrdavila/muxon/harness/internal/router"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

const connectTimeout = 45 * time.Second

// ProviderChoice is a provider the user can connect.
type ProviderChoice struct {
	ID    string
	Title string
	Def   config.ProviderDef
	// Model is what a new connection starts with. It is empty for a provider with
	// no known models; muxon then asks the provider.
	Model config.ModelDef
	// Local marks a server on the user's own machine. It needs no key, and its
	// models are known only once it answers.
	Local bool
}

// ProviderChoices lists every provider of the manifest and the user's
// catalog.json, the user's muxon-servers first and those on this computer last.
func ProviderChoices() []ProviderChoice {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		if manifest, err = config.LoadEmbeddedManifest(); err != nil {
			return nil
		}
	}
	return providerChoices(manifest)
}

func providerChoices(manifest *config.Manifest) []ProviderChoice {
	var servers, others, local []ProviderChoice
	for _, id := range manifest.ProviderIDs() {
		def := manifest.Providers[id]
		if id == router.OllamaProvider {
			continue
		}
		choice := ProviderChoice{ID: id, Title: cmp.Or(def.Title, id), Def: def}
		choice.Model, _ = manifest.DefaultModelFor(id)
		switch {
		case router.IsLocal(id, def):
			choice.Local = true
			local = append(local, choice)
		case def.MuxonServer:
			servers = append(servers, choice)
		default:
			others = append(others, choice)
		}
	}
	ollama := config.ProviderDef{Logo: cmp.Or(manifest.Providers[router.OllamaProvider].Logo, "ollama")}
	local = append(local, ProviderChoice{ID: router.OllamaProvider, Title: "Ollama", Def: ollama, Local: true})
	return slices.Concat(servers, others, local)
}

// FindProvider returns the choice with that id, number in [ProviderChoices] or title.
func FindProvider(arg string) (ProviderChoice, bool) {
	arg = strings.TrimSpace(arg)
	choices := ProviderChoices()
	for _, c := range choices {
		if c.ID == arg {
			return c, true
		}
	}
	if n, err := strconv.Atoi(arg); err == nil && n >= 1 && n <= len(choices) {
		return choices[n-1], true
	}
	for _, c := range choices {
		if strings.EqualFold(c.Title, arg) {
			return c, true
		}
	}
	return ProviderChoice{}, false
}

func findChoice(manifest *config.Manifest, id string) (ProviderChoice, bool) {
	choices := providerChoices(manifest)
	i := slices.IndexFunc(choices, func(c ProviderChoice) bool { return c.ID == id })
	if i < 0 {
		return ProviderChoice{}, false
	}
	return choices[i], true
}

// Key returns the API key muxon already has for the provider, or "". [LoadSettings]
// also tells why a key can't be read.
func (c ProviderChoice) Key() string {
	key, _, err := config.FindProviderKey(c.Def.APIKeyEnv, c.ID)
	if err != nil {
		return ""
	}
	return key
}

// Ready reports whether the provider can be connected without asking for a key.
func (c ProviderChoice) Ready() bool { return c.Local || c.SignedIn() || c.Key() != "" }

// Connection is a provider, the model in use and the manifest that describes both.
// Its methods never change a manifest that was handed out, so a copy stays valid
// while a goal runs with it.
type Connection struct {
	// Provider is nil when nothing is connected.
	Provider   provider.Provider
	ProviderID string
	Title      string
	Manifest   *config.Manifest
	Model      string
	// ModelGuessed is set when muxon picked the model, because the user never chose
	// one.
	ModelGuessed bool
	// route is what Provider was made for, and client the options for another one. A
	// connection without a route keeps its client for every model.
	route  router.Route
	client ConnectOptions
	// incognito keeps [Connection.Remember] from saving anything.
	incognito bool
}

// ConnectOptions says for whom a connection is made.
type ConnectOptions struct {
	// Manifest is the base of the connection's manifest. Nil uses the built-in one.
	Manifest *config.Manifest
	// SessionID is sent to providers that group requests by session.
	SessionID string
	// Version names muxon to the provider.
	Version string
	// Incognito is [Session.Incognito] of the session that the connection is for.
	Incognito bool
	// Model is the model to check and use. Empty means the last one of the provider,
	// or the one that new connections start with.
	Model string
}

// Connect connects c and checks it with one request. It saves key, and remembers
// the provider and model for the next session once the check passed. An empty key
// means the sign-in of the user, or else the key that muxon already has. A new key
// replaces a sign-in. A local provider needs neither.
func Connect(ctx context.Context, c ProviderChoice, key string, opt ConnectOptions) (Connection, error) {
	manifest, err := manifestCopy(opt.Manifest)
	if err != nil {
		return Connection{}, err
	}
	if key == "" && !c.Local && !c.SignedIn() {
		key = c.Key()
	}
	conn := Connection{ProviderID: c.ID, Title: c.Title, Manifest: manifest}
	if c.Local {
		err = conn.connectLocal(ctx, c, opt.Model)
	} else {
		err = conn.connectKey(ctx, c, key, opt)
	}
	if err != nil {
		return Connection{}, withoutKey(err, key)
	}
	conn.incognito = opt.Incognito
	conn.Remember()
	return conn, nil
}

// connectKey connects with key, or with the sign-in of the user if that is empty.
func (c *Connection) connectKey(ctx context.Context, choice ProviderChoice, key string, opt ConnectOptions) error {
	signedIn := choice.SignedIn()
	if key == "" && !signedIn {
		return errors.New("an API key is required")
	}
	if key != "" {
		if err := config.StoreProviderKey(choice.ID, key); err != nil {
			return fmt.Errorf("save key: %w", err)
		}
	}
	if err := config.RememberProvider(choice.ID, choice.Def.BaseURL, choice.Def.APIKeyEnv); err != nil {
		return fmt.Errorf("save provider: %w", err)
	}
	c.Manifest.Providers[choice.ID] = choice.Def
	client := choice
	if key != "" {
		client.Def.SignIn = nil
	}
	if client.dropOldListing() {
		if fresh, ok := FindProvider(choice.ID); ok {
			choice.Model, client.Model = fresh.Model, fresh.Model
		}
	}
	addKept(c.Manifest, choice.ID)
	if opt.Model != "" && findModel(c.Manifest, choice.ID, opt.Model) == nil {
		add, stop := learnModels(ctx, client)
		defer stop()
		add(c.Manifest)
	}
	if md := findModel(c.Manifest, choice.ID, opt.Model); md != nil {
		client.Model = *md
	}
	p, err := newClient(client, opt)
	if err != nil {
		return err
	}
	c.route, c.client = routeOf(client), ConnectOptions{SessionID: opt.SessionID, Version: opt.Version}
	addPrices, stop := learnModels(ctx, client)
	defer stop()
	check, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	model, guessed := opt.Model, false
	if model == "" && key == "" {
		if model, guessed, err = signedInModel(check, p, choice); err != nil {
			return err
		}
	}
	if model != "" {
		err = ping(check, p, model)
	} else {
		guessed, err = checkProvider(check, p, &choice)
	}
	if err != nil {
		return err
	}
	if key != "" && signedIn {
		if err := endSignIn(ctx, choice); err != nil {
			return err
		}
	}
	c.Manifest.SetPlan(choice.ID, key == "" && choice.Def.SignIn.Plan)
	choice.Def.PlanPays = c.Manifest.Providers[choice.ID].PlanPays
	choice.Model.PlanPays = choice.Def.PlanPays
	addPrices(c.Manifest)
	return c.use(p, choice, model, guessed)
}

// findModel returns a model of a provider by the name that the provider uses, or nil.
func findModel(manifest *config.Manifest, providerID, name string) *config.ModelDef {
	i := slices.IndexFunc(manifest.Models, func(md config.ModelDef) bool { return md.Provider == providerID && md.Model == name })
	if i < 0 {
		return nil
	}
	return &manifest.Models[i]
}

// signedInModel returns the model to start with after a sign-in: the last one of the user
// or the usual one, if the account may use it, and else the first that the provider lists.
// It is empty when the provider can't be asked.
func signedInModel(ctx context.Context, p provider.Provider, choice ProviderChoice) (model string, guessed bool, err error) {
	client, ok := p.(modelLister)
	if !ok {
		return "", false, nil
	}
	models, err := client.ListModels(ctx)
	if err != nil {
		return "", false, err
	}
	models = slices.DeleteFunc(models, provider.ModelInfo.NonChat)
	if len(models) == 0 {
		return "", false, errors.New("the provider lists no chat models for this account")
	}
	wanted := []string{choice.Model.Model}
	if config.LastProvider() == choice.ID {
		wanted = []string{config.LastModel(), choice.Model.Model}
	}
	for _, name := range wanted {
		if name != "" && slices.ContainsFunc(models, func(m provider.ModelInfo) bool { return m.ID == name }) {
			return name, false, nil
		}
	}
	first := slices.MinFunc(models, func(a, b provider.ModelInfo) int { return cmp.Compare(a.Position, b.Position) })
	return first.ID, true, nil
}

// newClient returns a client for choice that names muxon and the session.
func newClient(choice ProviderChoice, opt ConnectOptions) (provider.Provider, error) {
	p, err := router.NewProvider(&router.Binding{ProviderName: choice.ID, Provider: choice.Def, Model: &choice.Model})
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"User-Agent": "muxon/" + cmp.Or(opt.Version, "dev")}
	if header := choice.Def.SessionHeader; header != "" {
		headers[header] = cmp.Or(opt.SessionID, session.NewID())
	}
	switch client := p.(type) {
	case *openai.Client:
		client.Headers = headers
	case *anthropic.Client:
		client.Headers = headers
	}
	return p, nil
}

// use makes p the provider of c, with wanted as the model. If that is empty, it takes the
// one that the user last chose for p, or else the one of choice, which muxon may have
// guessed.
func (c *Connection) use(p provider.Provider, choice ProviderChoice, wanted string, guessed bool) error {
	installChoice(c.Manifest, choice)
	c.Provider = p
	model := wanted
	if model == "" {
		model = choice.Model.Model
		if saved := config.LastModel(); saved != "" && config.LastProvider() == c.ProviderID {
			model, guessed = saved, false
		}
	}
	if err := c.SetModel(model); err != nil {
		return err
	}
	c.ModelGuessed = guessed
	return nil
}

// renew returns what [Connect] would return for providerID, but without a request. It
// reports false if c does not show that this would work: the user has to be connected
// to that provider, with the same settings, and with the model that opt wants or else the
// saved one.
func (c Connection) renew(providerID string, opt ConnectOptions) (Connection, bool) {
	choice, ok := findChoice(opt.Manifest, providerID)
	if !ok || c.Provider == nil || c.Manifest == nil || c.ProviderID != providerID || c.Model != cmp.Or(opt.Model, config.LastModel()) {
		return Connection{}, false
	}
	manifest, err := manifestCopy(opt.Manifest)
	if err != nil {
		return Connection{}, false
	}
	next := Connection{ProviderID: choice.ID, Title: choice.Title, Manifest: manifest}
	if choice.Local {
		if router.LocalDef(choice.ID, choice.Def).BaseURL != c.Manifest.Providers[providerID].BaseURL {
			return Connection{}, false
		}
		local := slices.DeleteFunc(slices.Clone(c.Manifest.Models), func(m config.ModelDef) bool { return m.Provider != providerID })
		err := next.useLocal(choice, local, opt.Model)
		return next, err == nil
	}
	// The definition also says whether a plan pays, so it changes with a sign-in.
	if !reflect.DeepEqual(c.Manifest.Providers[providerID], choice.Def) {
		return Connection{}, false
	}
	p, err := newClient(choice, opt)
	if err != nil {
		return Connection{}, false
	}
	next.route, next.client = routeOf(choice), ConnectOptions{SessionID: opt.SessionID, Version: opt.Version}
	err = next.use(p, choice, opt.Model, false)
	return next, err == nil
}

// again returns c for another session. If it can't be renewed, both share the client.
func (c Connection) again(opt ConnectOptions) Connection {
	opt.Model = c.Model
	if conn, ok := c.renew(c.ProviderID, opt); ok {
		return conn
	}
	return c
}

// checkProvider sends one request. When no model is known, it asks the provider
// for one, sets it in choice and returns true.
func checkProvider(ctx context.Context, p provider.Provider, choice *ProviderChoice) (guessed bool, err error) {
	if choice.Model.Model != "" {
		return false, ping(ctx, p, choice.Model.Model)
	}
	client, ok := p.(modelLister)
	if !ok {
		return false, errors.New("no model is known for it; add one to catalog.json")
	}
	model, err := firstChatModel(ctx, client)
	if err != nil {
		return false, err
	}
	choice.Model = config.ModelDef{ID: choice.ID + "/" + model, Provider: choice.ID, Model: model}
	config.ApplyDefaults(&choice.Model.Capabilities)
	return true, nil
}

// ping checks with one small request that p answers with model.
func ping(ctx context.Context, p provider.Provider, model string) error {
	if client, ok := p.(*openai.Client); ok {
		return client.Ping(ctx, model)
	}
	_, err := p.Complete(ctx, provider.Request{
		ModelID: model, Messages: []provider.Message{{Role: "user", Content: "Reply with OK."}}, MaxOutputTokens: 16,
	})
	return err
}

func firstChatModel(ctx context.Context, client modelLister) (string, error) {
	models, err := client.ListModels(ctx)
	if err != nil {
		return "", err
	}
	for _, model := range models {
		if !model.NonChat() {
			return model.ID, nil
		}
	}
	return "", errors.New("the provider lists no chat models; add one to catalog.json")
}

// LocalModels asks a server on the user's own machine for the names of its models.
// That costs nothing and changes nothing, so it needs no connection.
func (c ProviderChoice) LocalModels(ctx context.Context) ([]string, error) {
	if !c.Local {
		return nil, fmt.Errorf("%s is not a server on this computer", c.Title)
	}
	models, err := router.ModelsOf(ctx, c.ID, c.Def)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(models))
	for i, model := range models {
		names[i] = model.Model
	}
	return names, nil
}

// connectLocal asks a local provider for its models and connects wanted, or one of them if
// that is empty.
func (c *Connection) connectLocal(ctx context.Context, choice ProviderChoice, wanted string) error {
	models, err := router.ModelsOf(ctx, choice.ID, choice.Def)
	if err != nil {
		return err
	}
	if err := c.useLocal(choice, models, wanted); err != nil {
		return err
	}
	return router.StartLocal(ctx, choice.ID, choice.Def)
}

// useLocal connects wanted, which has to be one of models. If that is empty, it connects
// the one used last, or the first that can call tools.
func (c *Connection) useLocal(choice ProviderChoice, models []config.ModelDef, wanted string) error {
	last := wanted
	if last == "" && config.LastProvider() == c.ProviderID {
		last = config.LastModel()
	}
	model, remembered, ok := pickLocalModel(models, last)
	if !ok && choice.RunsFiles() {
		return ErrNoModels
	}
	if !ok {
		return errors.New("no models installed; get one with: ollama pull <model>")
	}
	if wanted != "" && !remembered {
		return fmt.Errorf("%s is not installed", wanted)
	}
	router.InstallLocal(c.Manifest, choice.ID, choice.Def, models)
	c.Manifest.Roles["worker"] = config.RoleDef{ModelID: model.ID}
	bind, err := router.ResolveWorker(c.Manifest, "")
	if err != nil {
		return err
	}
	if c.Provider, err = router.NewProvider(bind); err != nil {
		return err
	}
	c.Model, c.ModelGuessed = model.Model, !remembered && len(models) > 1
	return nil
}

func pickLocalModel(models []config.ModelDef, last string) (model config.ModelDef, remembered, ok bool) {
	if len(models) == 0 {
		return config.ModelDef{}, false, false
	}
	model = models[0]
	for i := len(models) - 1; i >= 0; i-- {
		if models[i].Capabilities.ToolProtocol == "native" {
			model = models[i]
		}
	}
	for _, m := range models {
		if m.Model == last {
			return m, true, true
		}
	}
	return model, false, true
}

// Remember saves the provider and model for the next session, unless the connection is of an
// incognito chat. A failure is only logged, because the connection works without it.
func (c Connection) Remember() {
	if c.incognito {
		return
	}
	if err := errors.Join(config.SaveLastProvider(c.ProviderID), config.SaveLastModel(c.Model)); err != nil {
		slog.Warn("the provider and model are not saved for the next session", "err", err)
	}
}

// Start is the connection of a new session.
type Start struct {
	Connection
	// Reconnect names the provider to [Connect] first, because the last session
	// used it. It is set only when Provider is nil and the provider is ready.
	Reconnect string
	// Hint tells the user how to connect a provider when none is ready.
	Hint string
}

// StartConnection returns what a new session can use without asking anyone: the
// provider of the last session, else the worker of manifest. A worker that the
// user's catalog.json names comes before the last provider, unless that is local:
// a user who works locally is never moved to a cloud provider.
func StartConnection(manifest *config.Manifest) (Start, error) {
	last := config.LastProvider()
	choice, known := FindProvider(last)
	if known && choice.Local {
		return Start{Connection: Connection{ProviderID: last, Manifest: manifest}, Reconnect: last}, nil
	}
	bind, err := router.ResolveWorker(manifest, "")
	if err != nil {
		return Start{}, err
	}
	start := Start{Connection: Connection{ProviderID: bind.ProviderName, Manifest: manifest, Model: bind.Model.Model}}
	ready := known && choice.Ready()
	if ready && last != bind.ProviderName && !workerConfigured() {
		start.ProviderID, start.Model, start.Reconnect = last, "", last
		return start, nil
	}
	if start.Provider, err = router.NewProvider(bind); err == nil {
		start.route = routeOf(ProviderChoice{ID: bind.ProviderName, Def: bind.Provider, Model: *bind.Model})
		if err := start.restoreModel(); err != nil {
			slog.Warn("the model of the last session is not restored", "err", err)
		}
		return start, nil
	}
	if ready {
		start.Reconnect = last
		return start, nil
	}
	start.Hint = "No provider key yet. Set " + cmp.Or(bind.Provider.APIKeyEnv, "the provider API key") + ", or run: muxon auth login " + bind.ProviderName
	return start, nil
}

// workerConfigured reports whether the user's catalog.json names a worker model.
func workerConfigured() bool {
	cat, err := config.LoadCatalog()
	return err == nil && cat.Worker != ""
}

// restoreModel selects the model that an earlier session used with this provider.
func (c *Connection) restoreModel() error {
	saved := config.LastModel()
	if saved == "" || saved == c.Model || config.LastProvider() != c.ProviderID {
		return nil
	}
	return c.SetModel(saved)
}

// manifestCopy returns a copy of base, or of the built-in manifest, that is safe to
// change.
func manifestCopy(base *config.Manifest) (*config.Manifest, error) {
	if base == nil {
		embedded, err := config.LoadEmbeddedManifest()
		if err != nil {
			return nil, err
		}
		base = embedded
	}
	out := *base
	out.Providers = make(map[string]config.ProviderDef, len(base.Providers))
	for k, v := range base.Providers {
		out.Providers[k] = v
	}
	out.Roles = make(map[string]config.RoleDef, len(base.Roles))
	for k, v := range base.Roles {
		out.Roles[k] = v
	}
	out.Models = append([]config.ModelDef(nil), base.Models...)
	return &out, nil
}

// installChoice adds a provider to the manifest and makes its model the worker.
func installChoice(manifest *config.Manifest, c ProviderChoice) {
	manifest.Providers[c.ID] = c.Def
	if c.Model.ID == "" {
		return
	}
	found := false
	for i := range manifest.Models {
		if manifest.Models[i].ID == c.Model.ID {
			manifest.Models[i].Provider = c.ID
			manifest.Models[i].Model = c.Model.Model
			found = true
			break
		}
	}
	if !found {
		manifest.Models = append(manifest.Models, c.Model)
	}
	manifest.Roles["worker"] = config.RoleDef{ModelID: c.Model.ID}
}
