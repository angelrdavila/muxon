package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/openai"
	"github.com/PLACEHOLDER/muxon/harness/internal/router"
)

var openCodeGoBaseURL = "https://opencode.ai/zen/go/v1"

// ProviderChoice is one entry in /providers.
type ProviderChoice struct {
	ID        string
	Title     string
	BaseURL   string
	APIKeyEnv string
	ModelID   string
	ModelName string
	// Local marks a server on the user's own machine. It needs no key, and its
	// models are known only once it answers.
	Local bool
}

// ProviderChoices lists providers the session can connect: the user's
// muxon-servers, then OpenCode Go and the other built-in ones.
func ProviderChoices() []ProviderChoice {
	return append(companyChoices(), builtInChoices()...)
}

func companyChoices() []ProviderChoice {
	cat, err := config.LoadCatalog()
	if err != nil {
		return nil
	}
	var out []ProviderChoice
	seen := map[string]bool{}
	for _, md := range cat.Models {
		def := cat.Providers[md.Provider]
		if !def.MuxonServer || seen[md.Provider] {
			continue
		}
		seen[md.Provider] = true
		out = append(out, ProviderChoice{
			ID: md.Provider, Title: md.Provider, BaseURL: def.BaseURL, ModelID: md.ID, ModelName: md.Model,
		})
	}
	return out
}

func builtInChoices() []ProviderChoice {
	return []ProviderChoice{
		{
			ID:        "opencode-go",
			Title:     "OpenCode Go",
			BaseURL:   openCodeGoBaseURL,
			APIKeyEnv: "OPENCODE_API_KEY",
			ModelID:   "opencode-go-kimi",
			ModelName: "kimi-k2.7-code",
		},
		{
			ID:        "deepinfra",
			Title:     "DeepInfra",
			BaseURL:   "https://api.deepinfra.com/v1/openai",
			APIKeyEnv: "DEEPINFRA_API_KEY",
			ModelID:   "qwen4-35b",
			ModelName: "Qwen/Qwen4-35B-A3B",
		},
		{
			ID:        router.OllamaProvider,
			Title:     "Ollama",
			ModelName: "local models",
			Local:     true,
		},
	}
}

type providerConnected struct {
	choice   ProviderChoice
	provider provider.Provider
	manifest *config.Manifest
	err      error
	// chooseModel opens the model picker, because nobody chose the model yet.
	chooseModel bool
}

func choiceByArg(arg string) (ProviderChoice, bool) {
	arg = strings.TrimSpace(arg)
	choices := ProviderChoices()
	if n, err := strconv.Atoi(arg); err == nil && n >= 1 && n <= len(choices) {
		return choices[n-1], true
	}
	for _, c := range choices {
		if c.ID == arg || strings.EqualFold(c.Title, arg) {
			return c, true
		}
	}
	return ProviderChoice{}, false
}

func knownProviderKey(c ProviderChoice) string {
	if c.APIKeyEnv != "" {
		if v := os.Getenv(c.APIKeyEnv); v != "" {
			return v
		}
	}
	if v, err := config.ResolveProviderKey(c.APIKeyEnv, c.ID); err == nil && v != "" {
		return v
	}
	if v, err := config.OpenCodeAuthKey(c.ID); err == nil && v != "" {
		return v
	}
	return ""
}

func (m *Model) providersCommand(rest string) tea.Cmd {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		m.pickerOpen = true
		m.pickerIndex = 0
		return nil
	}
	choice, ok := choiceByArg(rest)
	if !ok {
		m.appendLine("[error] unknown provider " + rest + " · try /providers")
		return nil
	}
	return m.selectProvider(choice)
}

func (m *Model) selectProvider(c ProviderChoice) tea.Cmd {
	m.pickerOpen = false
	if c.Local {
		return m.connectLocal(c)
	}
	secret := knownProviderKey(c)
	if secret == "" {
		m.awaitingKey = c.ID
		m.keyInput.SetValue("")
		return m.keyInput.Focus()
	}
	return m.beginConnect(c, secret)
}

func (m Model) updatePicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	choices := ProviderChoices()
	switch msg.String() {
	case "esc", "ctrl+c", "q":
		m.pickerOpen = false
		return m, nil
	case "up", "k", "shift+tab":
		m.pickerIndex = (m.pickerIndex + len(choices) - 1) % len(choices)
		return m, nil
	case "down", "j", "tab":
		m.pickerIndex = (m.pickerIndex + 1) % len(choices)
		return m, nil
	case "enter":
		cmd := m.selectProvider(choices[m.pickerIndex])
		return m, cmd
	}
	if c, ok := choiceByArg(msg.String()); ok {
		cmd := m.selectProvider(c)
		return m, cmd
	}
	return m, nil
}

func (m Model) pickerView() string {
	rows := []string{textStyle.Bold(true).Render("Connect a provider"), ""}
	for i, c := range ProviderChoices() {
		cursor := "  "
		title := textStyle.Render(c.Title)
		if i == m.pickerIndex {
			cursor = accentStyle.Render("› ")
			title = accentStyle.Bold(true).Render(c.Title)
		}
		status := mutedStyle.Render("needs key")
		switch {
		case c.Local:
			status = successStyle.Render("free, no key")
		case knownProviderKey(c) != "":
			status = successStyle.Render("key found")
		}
		rows = append(rows, fmt.Sprintf("%s%s  %s  %s", cursor, padRight(title, 14), mutedStyle.Render(padRight(c.ModelName, 16)), status))
	}
	rows = append(rows, "", mutedStyle.Render("↑↓ select · enter connect · esc close"))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorAccent).
		Padding(1, 3).
		Render(strings.Join(rows, "\n"))
}

// beginConnect saves the key, builds the client, and checks it with one request.
func (m *Model) beginConnect(c ProviderChoice, secret string) tea.Cmd {
	m.awaitingKey = ""
	m.keyInput.SetValue("")
	if secret == "" {
		m.appendLine("[error] an API key is required for " + c.Title)
		return nil
	}
	if err := config.StoreProviderKey(c.ID, secret); err != nil {
		m.appendLine("[error] save key: " + err.Error())
		return nil
	}
	if err := config.RememberProvider(c.ID, c.BaseURL, c.APIKeyEnv); err != nil {
		m.appendLine("[error] save provider: " + err.Error())
		return nil
	}
	manifest, err := m.manifestCopy()
	if err != nil {
		m.appendLine("[error] " + err.Error())
		return nil
	}
	installChoice(manifest, c)
	bind, err := router.ResolveWorker(manifest, "")
	if err != nil {
		m.appendLine("[error] " + err.Error())
		return nil
	}
	p, err := router.NewProvider(bind)
	if err != nil {
		m.appendLine("[error] " + err.Error())
		return nil
	}
	client, isOpenAI := p.(*openai.Client)
	if isOpenAI {
		if client.Headers == nil {
			client.Headers = map[string]string{}
		}
		client.Headers["User-Agent"] = "muxon/" + displayVersion(m.opt.Version)
		client.Headers["x-opencode-session"] = m.opt.SessionID
	}
	m.connecting = c.Title
	return func() tea.Msg {
		if !isOpenAI {
			return providerConnected{choice: c, provider: p, manifest: manifest}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		err := client.Ping(ctx, c.ModelName)
		return providerConnected{choice: c, provider: p, manifest: manifest, err: err}
	}
}

// connectLocal asks Ollama for its models and connects the one used last, or the
// first that can call tools.
func (m *Model) connectLocal(c ProviderChoice) tea.Cmd {
	manifest, err := m.manifestCopy()
	if err != nil {
		m.appendLine("[error] " + err.Error())
		return nil
	}
	last := ""
	if config.LastProvider() == c.ID {
		last = config.LastModel()
	}
	m.connecting = c.Title
	return func() tea.Msg {
		models, err := router.LocalModels(context.Background())
		if err != nil {
			return providerConnected{choice: c, err: err}
		}
		model, remembered, ok := pickLocalModel(models, last)
		if !ok {
			return providerConnected{choice: c, err: errors.New("no models installed; get one with: ollama pull <model>")}
		}
		router.InstallLocalModels(manifest, models)
		manifest.Roles["worker"] = config.RoleDef{ModelID: model.ID}
		bind, err := router.ResolveWorker(manifest, "")
		if err != nil {
			return providerConnected{choice: c, err: err}
		}
		p, err := router.NewProvider(bind)
		c.ModelID, c.ModelName = model.ID, model.Model
		return providerConnected{choice: c, provider: p, manifest: manifest, err: err, chooseModel: !remembered && len(models) > 1}
	}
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

// manifestCopy returns a copy of the session's manifest that is safe to change.
func (m *Model) manifestCopy() (*config.Manifest, error) {
	base := m.opt.Manifest
	if base == nil {
		embedded, err := config.LoadEmbeddedManifest()
		if err != nil {
			return nil, err
		}
		base = embedded
	}
	return cloneManifest(base), nil
}

func (m *Model) finishConnect(msg providerConnected) {
	m.connecting = ""
	if msg.err != nil {
		m.appendLine("[error] could not connect to " + msg.choice.Title + ": " + msg.err.Error())
		return
	}
	m.opt.Provider = msg.provider
	m.opt.ProviderID = msg.choice.ID
	m.opt.Manifest = msg.manifest
	m.choice = msg.choice
	m.modelEpoch++
	m.modelsLoading = false
	m.modelsAuthoritative = false
	m.modelChoices = nil
	m.modelsNonChat = nil
	m.modelsUnknownKind = 0
	m.modelPicker = false
	model := msg.choice.ModelName
	if !msg.choice.Local && config.LastProvider() == msg.choice.ID {
		if saved := config.LastModel(); saved != "" {
			model = saved
		}
	}
	if err := m.applyWorkerModel(model); err != nil {
		m.opt.WorkerModel = model
		m.appendLine("[error] " + err.Error())
	}
	_ = config.SaveLastProvider(msg.choice.ID)
	_ = config.SaveLastModel(m.opt.WorkerModel)
	m.appendLine("[connected] " + msg.choice.Title + " · " + m.opt.WorkerModel)
}

// autoConnect reconnects the provider saved by the last session when its key is available.
func (m *Model) autoConnect(id string) tea.Cmd {
	c, ok := choiceByArg(id)
	if !ok {
		return nil
	}
	if c.Local {
		return m.connectLocal(c)
	}
	secret := knownProviderKey(c)
	if secret == "" {
		return nil
	}
	return m.beginConnect(c, secret)
}

func cloneManifest(src *config.Manifest) *config.Manifest {
	out := *src
	out.Providers = make(map[string]config.ProviderDef, len(src.Providers))
	for k, v := range src.Providers {
		out.Providers[k] = v
	}
	out.Roles = make(map[string]config.RoleDef, len(src.Roles))
	for k, v := range src.Roles {
		out.Roles[k] = v
	}
	out.Models = append([]config.ModelDef(nil), src.Models...)
	return &out
}

func installChoice(manifest *config.Manifest, c ProviderChoice) {
	manifest.Providers[c.ID] = config.ProviderDef{
		API:         "openai_chat",
		BaseURL:     c.BaseURL,
		APIKeyEnv:   c.APIKeyEnv,
		MuxonServer: manifest.Providers[c.ID].MuxonServer,
	}
	found := false
	for i := range manifest.Models {
		if manifest.Models[i].ID == c.ModelID {
			manifest.Models[i].Provider = c.ID
			manifest.Models[i].Model = c.ModelName
			found = true
			break
		}
	}
	if !found {
		manifest.Models = append(manifest.Models, config.ModelDef{
			ID:       c.ModelID,
			Provider: c.ID,
			Model:    c.ModelName,
			Capabilities: config.Capabilities{
				ContextWindow:     131072,
				ToolProtocol:      "native",
				EditFormat:        "search_replace",
				PromptVariant:     "compact",
				ParallelToolCalls: true,
			},
		})
		config.ApplyDefaults(&manifest.Models[len(manifest.Models)-1].Capabilities)
	}
	manifest.Roles["worker"] = config.RoleDef{ModelID: c.ModelID}
}
