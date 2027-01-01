package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/director"
)

func longSession(t *testing.T) Model {
	t.Helper()
	m := sessionModel(t.TempDir())
	for i := range 60 {
		m.appendLine(fmt.Sprintf("[assistant] row-%02d", i))
	}
	return m
}

func send(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	updated, _ := m.Update(msg)
	return updated.(Model)
}

func TestScrollTranscript(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		up, down tea.Msg
	}{
		{"page keys", tea.KeyMsg{Type: tea.KeyPgUp}, tea.KeyMsg{Type: tea.KeyPgDown}},
		{
			"wheel",
			tea.MouseMsg{Button: tea.MouseButtonWheelUp, Action: tea.MouseActionPress},
			tea.MouseMsg{Button: tea.MouseButtonWheelDown, Action: tea.MouseActionPress},
		},
	}
	for _, tt := range tests {
		for _, state := range []string{"idle", director.StateActing} {
			t.Run(tt.name+"/"+state, func(t *testing.T) {
				m := longSession(t)
				m.state = state
				bottom := m.viewport.YOffset
				m = send(t, m, tt.up)
				if m.viewport.YOffset >= bottom {
					t.Fatalf("YOffset after scrolling up = %d, want < %d", m.viewport.YOffset, bottom)
				}
				if !strings.Contains(m.View(), "scrolled up") {
					t.Errorf("View() missing the scrolled-up hint:\n%s", m.View())
				}
				m = send(t, m, tt.down)
				if m.viewport.YOffset != bottom {
					t.Errorf("YOffset after scrolling back = %d, want %d", m.viewport.YOffset, bottom)
				}
			})
		}
	}
}

func TestNewOutputKeepsScrollPosition(t *testing.T) {
	t.Parallel()
	m := send(t, longSession(t), tea.KeyMsg{Type: tea.KeyPgUp})
	want := m.viewport.YOffset
	m = send(t, m, assistantLine{text: "newest"})
	if m.viewport.YOffset != want {
		t.Errorf("YOffset after new output = %d, want %d", m.viewport.YOffset, want)
	}
	updated, _ := m.submit("/cost")
	if m = updated.(Model); !m.viewport.AtBottom() {
		t.Error("submit did not return to the bottom")
	}
}

func TestResizeKeepsFollowingOutput(t *testing.T) {
	t.Parallel()
	m := send(t, longSession(t), tea.WindowSizeMsg{Width: 60, Height: 16})
	if !m.viewport.AtBottom() {
		t.Error("resize at the bottom stopped following output")
	}
}
