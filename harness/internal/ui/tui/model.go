package tui

import (
	"context"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

type modelsLoaded struct {
	list  app.ModelList
	err   error
	epoch int
}

// othersLoaded brings the models of the providers that are not in use. asked is unset for
// those that muxon knows without asking.
type othersLoaded struct {
	models []app.ModelOption
	err    error
	asked  bool
	epoch  int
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
	return tea.Batch(m.loadModels(), m.loadOthers())
}

// loadOthers reads the models of the other providers: first those that muxon knows, then
// what the providers answer.
func (m *Model) loadOthers() tea.Cmd {
	if m.othersLoading || m.othersAsked {
		return nil
	}
	m.othersLoading = true
	epoch, conn := m.modelEpoch, m.conn()
	load := func(ask bool) tea.Cmd {
		return func() tea.Msg {
			models, err := app.OtherModels(context.Background(), conn, ask)
			return othersLoaded{models: models, err: err, asked: ask, epoch: epoch}
		}
	}
	return tea.Batch(load(false), load(true))
}

func (m *Model) finishOthers(msg othersLoaded) {
	if msg.epoch != m.modelEpoch || m.othersAsked {
		return
	}
	at, moved := m.pickedOption()
	m.otherModels = msg.models
	if msg.asked {
		m.othersLoading, m.othersAsked = false, true
		if msg.err != nil {
			m.othersNote = "some providers did not answer"
			m.appendLine("[warn] these providers did not list their models, so muxon shows the ones it knows: " + strings.ReplaceAll(msg.err.Error(), "\n", "; "))
		}
	}
	if moved {
		m.restoreOption(at)
	}
}

func (m *Model) loadModels() tea.Cmd {
	if m.modelsLoading || m.modelsAuthoritative {
		return nil
	}
	if !m.conn().CanListModels() {
		if m.conn().Model != "" && len(m.modelChoices) == 0 {
			m.modelChoices = m.conn().KnownModels()
		}
		return nil
	}
	m.modelsLoading = true
	epoch, conn := m.modelEpoch, m.conn()
	return func() tea.Msg {
		list, err := conn.ListModels(context.Background())
		return modelsLoaded{list: list, err: err, epoch: epoch}
	}
}

func (m *Model) finishModels(msg modelsLoaded) {
	if msg.epoch != m.modelEpoch {
		return
	}
	m.modelsLoading = false
	conn, err := m.conn(), msg.err
	if err == nil {
		err = conn.AddModels(msg.list)
	}
	if err != nil {
		m.appendLine("[error] could not list models: " + err.Error())
		if m.conn().Model != "" {
			m.modelChoices = []string{m.conn().Model}
		}
		return
	}
	m.session.SetConnection(conn)
	m.modelsAuthoritative = true
	m.modelsNonChat = msg.list.NonChat()
	m.modelsUnknownKind = msg.list.UnknownKind()
	m.modelChoices = conn.ChatModels(msg.list)
	m.resetModelIndex()
}

func (m *Model) modelCommand(rest string) tea.Cmd {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		return m.openModelPicker()
	}
	own := slices.ContainsFunc(m.modelChoices, func(name string) bool { return strings.EqualFold(name, rest) })
	if option, ok := app.FindRef(m.modelOptions(), rest); ok && !own {
		return m.pickOption(option)
	}
	if _, known := app.MatchModel(m.modelChoices, rest); !known {
		if option, ok := app.FindOption(m.otherModels, rest); ok {
			return m.pickOption(option)
		}
	}
	if m.conn().Provider == nil {
		m.appendLine("[error] no provider connected · run /providers")
		return nil
	}
	m.selectModel(rest)
	return nil
}

// pickOption uses a model of any provider. It connects the provider first if it is not in
// use, and asks for its key if muxon has none.
func (m *Model) pickOption(option app.ModelOption) tea.Cmd {
	if option.ProviderID == m.conn().ProviderID && m.conn().Provider != nil {
		m.selectModel(option.Name)
		return nil
	}
	choice, ok := app.FindProvider(option.ProviderID)
	if !ok {
		m.appendLine("[error] unknown provider " + option.ProviderID)
		return nil
	}
	m.modelPicker = false
	m.wanted = option
	return m.selectProvider(choice)
}

func (m *Model) selectModel(name string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return
	}
	if matched, ok := app.MatchModel(m.modelChoices, name); ok {
		name = matched
	} else if kind := m.nonChatKind(name); kind != "" {
		m.appendLine("[error] " + name + " is not a chat model (" + kind + ")")
		return
	} else if m.modelsAuthoritative || strings.ContainsAny(name, " \t") {
		m.appendLine("[error] unknown model " + name)
		return
	}
	conn := m.conn()
	if err := conn.SetModel(name); err != nil {
		m.appendLine("[error] " + err.Error())
		return
	}
	m.session.CancelEscalation()
	m.session.SetConnection(conn)
	m.modelPicker = false
	conn.Remember()
	m.appendLine("[harness] model " + name)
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
	return m.modelRows(m.filterOptions(rest)), true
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
