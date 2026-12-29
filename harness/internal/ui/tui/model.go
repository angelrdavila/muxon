package tui

import (
	"context"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/ollama"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/openai"
	"github.com/PLACEHOLDER/muxon/harness/internal/router"
)

type modelsLoaded struct {
	models []openai.ModelInfo
	// local holds the models of an Ollama server, with their settings.
	local []config.ModelDef
	err   error
	epoch int
}

func wantsModelList(raw string) bool {
	token, _, _ := strings.Cut(strings.TrimPrefix(raw, "/"), " ")
	token = strings.ToLower(token)
	return token == "model" || token == "models"
}

func (m *Model) noteInputChange() tea.Cmd {
	m.completeDismissed = false
	m.completeIndex = 0
	m.layout()
	return m.ensureModels()
}

func (m *Model) ensureModels() tea.Cmd {
	if !wantsModelList(m.input.Value()) && !m.modelPicker {
		return nil
	}
	return m.loadModels()
}

func (m *Model) loadModels() tea.Cmd {
	if m.modelsLoading || m.modelsAuthoritative {
		return nil
	}
	if _, ok := m.opt.Provider.(*ollama.Client); ok {
		return m.loadLocalModels()
	}
	client, ok := m.opt.Provider.(*openai.Client)
	if !ok {
		if m.opt.WorkerModel != "" && len(m.modelChoices) == 0 {
			m.modelChoices = orderModels(m.manifestModels(), m.opt.WorkerModel)
		}
		return nil
	}
	m.modelsLoading = true
	epoch := m.modelEpoch
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		models, err := client.ListModels(ctx)
		return modelsLoaded{models: models, err: err, epoch: epoch}
	}
}

// manifestModels returns the connected provider's models that muxon knows, for a
// provider that muxon can't ask.
func (m *Model) manifestModels() []string {
	if m.opt.Manifest == nil {
		return nil
	}
	var names []string
	for _, md := range m.opt.Manifest.Models {
		if md.Provider == m.opt.ProviderID {
			names = append(names, md.Model)
		}
	}
	return names
}

func (m *Model) loadLocalModels() tea.Cmd {
	m.modelsLoading = true
	epoch := m.modelEpoch
	return func() tea.Msg {
		local, err := router.LocalModels(context.Background())
		loaded := modelsLoaded{local: local, err: err, epoch: epoch}
		for _, model := range local {
			loaded.models = append(loaded.models, openai.ModelInfo{ID: model.Model, Kind: "chat"})
		}
		return loaded
	}
}

func (m *Model) finishModels(msg modelsLoaded) {
	if msg.epoch != m.modelEpoch {
		return
	}
	m.modelsLoading = false
	if msg.err != nil {
		m.appendLine("[error] could not list models: " + msg.err.Error())
		if m.opt.WorkerModel != "" {
			m.modelChoices = []string{m.opt.WorkerModel}
		}
		return
	}
	if len(msg.local) > 0 && m.opt.Manifest != nil {
		m.opt.Manifest = cloneManifest(m.opt.Manifest)
		router.InstallLocalModels(m.opt.Manifest, msg.local)
	}
	m.modelsAuthoritative = true
	m.setModels(msg.models)
	m.resetModelIndex()
}

// setModels keeps the models that can chat and sets aside those the provider says cannot.
func (m *Model) setModels(models []openai.ModelInfo) {
	var names []string
	m.modelsNonChat = nil
	m.modelsUnknownKind = 0
	for _, info := range models {
		if info.NonChat() {
			m.modelsNonChat = append(m.modelsNonChat, info)
			continue
		}
		if info.Kind == "" {
			m.modelsUnknownKind++
		}
		names = append(names, info.ID)
	}
	sort.SliceStable(names, func(i, j int) bool {
		return m.modelPrice(names[i]) != "" && m.modelPrice(names[j]) == ""
	})
	m.modelChoices = orderModels(names, m.opt.WorkerModel)
}

func orderModels(names []string, current string) []string {
	if current == "" {
		return names
	}
	out := []string{current}
	for _, name := range names {
		if name != current {
			out = append(out, name)
		}
	}
	return out
}

func (m *Model) modelCommand(rest string) tea.Cmd {
	if m.opt.Provider == nil {
		m.appendLine("[error] no provider connected · run /providers")
		return nil
	}
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return m.openModelPicker()
	}
	m.selectModel(rest)
	return nil
}

func (m *Model) selectModel(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if matched, ok := matchModelName(m.modelChoices, name); ok {
		name = matched
	} else if kind := m.nonChatKind(name); kind != "" {
		m.appendLine("[error] " + name + " is not a chat model (" + kind + ")")
		return
	} else if m.modelsAuthoritative || strings.ContainsAny(name, " \t") {
		m.appendLine("[error] unknown model " + name)
		return
	}
	if err := m.applyWorkerModel(name); err != nil {
		m.appendLine("[error] " + err.Error())
		return
	}
	m.modelPicker = false
	_ = config.SaveLastProvider(m.opt.ProviderID)
	_ = config.SaveLastModel(name)
	m.appendLine("[harness] model " + name)
}

// restoreModel selects the model saved for providerID by an earlier session.
func (m *Model) restoreModel(providerID string) {
	saved := config.LastModel()
	if saved == "" || saved == m.opt.WorkerModel || config.LastProvider() != providerID {
		return
	}
	if err := m.applyWorkerModel(saved); err != nil {
		m.appendLine("[error] " + err.Error())
	}
}

func (m *Model) applyWorkerModel(name string) error {
	if m.opt.Manifest == nil {
		embedded, err := config.LoadEmbeddedManifest()
		if err != nil {
			return err
		}
		m.opt.Manifest = cloneManifest(embedded)
	}
	providerID := m.opt.ProviderID
	if providerID == "" {
		providerID = workerProvider(m.opt.Manifest)
	}
	if _, ok := m.opt.Manifest.Providers[providerID]; !ok && m.choice.ID == providerID {
		installChoice(m.opt.Manifest, m.choice)
	}
	installWorkerModel(m.opt.Manifest, providerID, name)
	m.opt.WorkerModel = name
	m.escalateTo = ""
	return m.resizeLocalWindow()
}

// workerProvider returns the provider of the manifest's worker model.
func workerProvider(manifest *config.Manifest) string {
	if manifest == nil {
		embedded, err := config.LoadEmbeddedManifest()
		if err != nil {
			return ""
		}
		manifest = embedded
	}
	worker, err := manifest.ResolveRole("worker")
	if err != nil {
		return ""
	}
	return worker.Provider
}

// resizeLocalWindow replaces an Ollama client, which carries the context window
// of one model, by one for the current model.
func (m *Model) resizeLocalWindow() error {
	if _, ok := m.opt.Provider.(*ollama.Client); !ok {
		return nil
	}
	bind, err := router.ResolveWorker(m.opt.Manifest, "")
	if err != nil {
		return err
	}
	p, err := router.NewProvider(bind)
	if err != nil {
		return err
	}
	m.opt.Provider = p
	return nil
}

// installWorkerModel points the worker role at modelName.
// Capabilities are copied from the current worker on the same provider so the
// new model keeps that endpoint's tool protocol.
func installWorkerModel(manifest *config.Manifest, providerID, modelName string) {
	if manifest.Roles == nil {
		manifest.Roles = map[string]config.RoleDef{}
	}
	if manifest.Providers == nil {
		manifest.Providers = map[string]config.ProviderDef{}
	}
	if _, ok := manifest.Providers[providerID]; !ok {
		manifest.Providers[providerID] = config.ProviderDef{API: "openai_chat"}
	}
	caps := config.Capabilities{}
	if cur, err := manifest.ResolveRole("worker"); err == nil && cur.Provider == providerID {
		caps = cur.Capabilities
	}
	config.ApplyDefaults(&caps)
	for i := range manifest.Models {
		if manifest.Models[i].Provider == providerID && manifest.Models[i].Model == modelName {
			manifest.Roles["worker"] = config.RoleDef{ModelID: manifest.Models[i].ID}
			return
		}
	}
	id := providerID + "/" + modelName
	if _, err := manifest.ResolveModel(id); err == nil {
		id += "-worker"
	}
	manifest.Models = append(manifest.Models, config.ModelDef{
		ID:           id,
		Provider:     providerID,
		Model:        modelName,
		Capabilities: caps,
	})
	manifest.Roles["worker"] = config.RoleDef{ModelID: id}
}

func matchModelName(choices []string, query string) (string, bool) {
	query = strings.TrimSpace(query)
	if query == "" {
		return "", false
	}
	terms := searchTerms(query)
	var hits []string
	for _, name := range choices {
		if strings.EqualFold(name, query) {
			return name, true
		}
		if containsAll(strings.ToLower(name), terms) {
			hits = append(hits, name)
		}
	}
	if len(hits) == 1 {
		return hits[0], true
	}
	return "", false
}

func (m Model) modelSuggestions(raw string) ([]suggestion, bool) {
	if !strings.HasPrefix(raw, "/") || strings.Contains(raw, "\n") {
		return nil, false
	}
	token, rest, hasSpace := strings.Cut(strings.TrimPrefix(raw, "/"), " ")
	token = strings.ToLower(token)
	if !hasSpace || (token != "model" && token != "models") {
		return nil, false
	}
	return m.modelRows(m.filterModels(rest)), true
}

func sliceWindow(n, idx, limit int) (start, selected int) {
	if n == 0 {
		return 0, 0
	}
	if idx < 0 || idx >= n {
		idx = 0
	}
	if n <= limit {
		return 0, idx
	}
	start = idx - limit/2
	if start < 0 {
		start = 0
	}
	if start+limit > n {
		start = n - limit
	}
	return start, idx - start
}
