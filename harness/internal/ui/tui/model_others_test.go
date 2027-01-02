package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

// withOthers opens the models of a session that uses opencode-go, with two more providers:
// zorp has a key and keyless has none. Both serve every model.
func withOthers(t *testing.T) Model {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			fmt.Fprint(w, `{"data":[{"id":"org/one","pricing":{"prompt":"0.000001","completion":"0.000002"}}]}`)
			return
		}
		var body struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(srv.Close)
	m := pickerModel(t, 110, 40, chatModels("gpt-6-luna", "kimi-k2.7-code"))
	catalog := strings.ReplaceAll(`{"providers":{"zorp":{"base_url":"URL","title":"Zorp"},"keyless":{"base_url":"URL","title":"Keyless"}},
		"models":[{"id":"k1","provider":"keyless","model":"org/locked"}]}`, "URL", srv.URL)
	if err := os.WriteFile(filepath.Join(os.Getenv("MUXON_HOME"), "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
	if err := config.StoreProviderKey("zorp", "k"); err != nil {
		t.Fatal(err)
	}
	models, err := app.OtherModels(t.Context(), m.conn(), true)
	updated, _ := m.Update(othersLoaded{models: models, err: err, asked: true, epoch: m.modelEpoch})
	return updated.(Model)
}

// finish runs a command that connects and gives its result to m.
func finish(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatal("nothing was started")
	}
	msgs := []tea.Msg{cmd()}
	if batch, ok := msgs[0].(tea.BatchMsg); ok {
		msgs = nil
		for _, part := range batch {
			if part != nil {
				msgs = append(msgs, part())
			}
		}
	}
	for _, msg := range msgs {
		if _, ok := msg.(providerConnected); ok {
			updated, _ := m.Update(msg)
			return updated.(Model)
		}
	}
	t.Fatalf("it did not connect: %v", msgs)
	return m
}

func TestModelPickerShowsOtherProviders(t *testing.T) {
	m := withOthers(t)
	m = press(t, m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("org/")})
	view := m.View()
	for _, want := range []string{"org/one", "Zorp · $1.00 in / $2.00 out per 1M", "org/locked", "Keyless · price unknown · needs a key"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
}

func TestPickAModelOfAnotherProvider(t *testing.T) {
	m := withOthers(t)
	m.modelPicker = false
	m = finish(t, m, m.modelCommand("zorp/org/one"))
	if conn := m.conn(); conn.ProviderID != "zorp" || conn.Model != "org/one" {
		t.Errorf("the session uses %s of %s: %s", conn.Model, conn.ProviderID, m.transcriptText())
	}
}

func TestPickAModelThatNeedsAKey(t *testing.T) {
	m := withOthers(t)
	m.modelPicker = false
	m.modelCommand("keyless/org/locked")
	if m.awaitingKey != "keyless" {
		t.Fatalf("it asks for the key of %q", m.awaitingKey)
	}
	m.keyInput.SetValue("secret-key")
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = finish(t, updated.(Model), cmd)
	if conn := m.conn(); conn.ProviderID != "keyless" || conn.Model != "org/locked" {
		t.Errorf("the session uses %s of %s: %s", conn.Model, conn.ProviderID, m.transcriptText())
	}
}

func TestCancelledKeyForgetsTheModel(t *testing.T) {
	m := withOthers(t)
	m.modelPicker = false
	m.modelCommand("keyless/org/locked")
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.awaitingKey != "" || m.wanted.Name != "" {
		t.Errorf("after Escape it waits for %q and wants %q", m.awaitingKey, m.wanted.Name)
	}
}

func TestProvidersThatDoNotAnswer(t *testing.T) {
	m := withOthers(t)
	m.othersAsked = false
	updated, _ := m.Update(othersLoaded{models: m.otherModels, err: errors.New("zorp: no list"), asked: true, epoch: m.modelEpoch})
	m = updated.(Model)
	if !strings.Contains(m.transcriptText(), "zorp: no list") || !strings.Contains(m.View(), "some providers did not answer") {
		t.Errorf("the failure is not shown:\n%s", m.View())
	}
}

func TestSameTextForTwoProviders(t *testing.T) {
	m := withOthers(t)
	m.modelPicker = false
	m.modelChoices = append(m.modelChoices, "zorp/org/one")
	rows := map[string]string{}
	for _, row := range m.modelRows(m.filterOptions("org/one")) {
		rows[row.insert] = row.desc
	}
	if len(rows) != 2 || !strings.Contains(rows["/model zorp org/one"], "Zorp") {
		t.Fatalf("the rows insert %q", rows)
	}
	typed := m
	typed.modelCommand("zorp/org/one")
	if conn := typed.conn(); conn.ProviderID != "opencode-go" || conn.Model != "zorp/org/one" {
		t.Errorf("the name of a model in use's provider picks %s of %s", conn.Model, conn.ProviderID)
	}
	m = finish(t, m, m.modelCommand("zorp org/one"))
	if conn := m.conn(); conn.ProviderID != "zorp" || conn.Model != "org/one" {
		t.Errorf("the session uses %s of %s", conn.Model, conn.ProviderID)
	}
}

func TestModelWithTheProviderInUse(t *testing.T) {
	m := withOthers(t)
	m.modelPicker = false
	m.modelCommand("opencode-go/gpt-6-luna")
	if conn := m.conn(); conn.ProviderID != "opencode-go" || conn.Model != "gpt-6-luna" {
		t.Errorf("the session uses %s of %s: %s", conn.Model, conn.ProviderID, m.transcriptText())
	}
}

func TestSortTheModelPicker(t *testing.T) {
	m := withOthers(t)
	m.modelSearch.SetValue("o")
	m.modelPickerIndex = 2
	shown := func() string {
		var names []string
		for _, option := range m.pickerOptions() {
			if option.ProviderID == "zorp" || option.ProviderID == "keyless" {
				names = append(names, option.ProviderID)
			}
		}
		return strings.Join(names, " ")
	}
	sortKey := tea.KeyMsg{Type: tea.KeyCtrlS}
	m = press(t, m, sortKey)
	if m.modelOrder != app.OrderByName || m.modelPickerIndex != 0 || !strings.Contains(m.View(), "sort by name") {
		t.Errorf("sorted by %q at %d:\n%s", m.modelOrder, m.modelPickerIndex, m.View())
	}
	m = press(t, m, sortKey)
	options := m.pickerOptions()
	if m.modelOrder != app.OrderByCost || !strings.Contains(m.View(), "sort by token cost") || shown() != "zorp keyless" {
		t.Errorf("sorted by %q the providers are %q:\n%s", m.modelOrder, shown(), m.View())
	}

	first := options[0]
	m.othersAsked = false
	updated, _ := m.Update(othersLoaded{models: nil, asked: true, epoch: m.modelEpoch})
	m = updated.(Model)
	if at, ok := m.pickedOption(); first.ProviderID == m.conn().ProviderID && (!ok || at.ID() != first.ID()) {
		t.Errorf("after the list changed the picker is at %q, want %q", at.ID(), first.ID())
	}

	m = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if at, _ := m.pickedOption(); !at.InUse {
		t.Errorf("without a search the picker is at %q, want the model in use", at.ID())
	}
	m = press(t, m, sortKey)
	if m.modelOrder != app.UsualOrder || !m.pickerOptions()[0].InUse {
		t.Errorf("the third time it is sorted by %q", m.modelOrder)
	}
}
