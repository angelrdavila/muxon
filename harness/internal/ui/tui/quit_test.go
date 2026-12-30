package tui

import (
	"context"
	"io"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

func TestAskedToQuitStopsProcesses(t *testing.T) {
	m, _ := withProcess(t)
	if live := m.session.LiveProcesses(); len(live) != 1 {
		t.Fatalf("%d processes run, want 1", len(live))
	}
	screen, keys := io.Pipe()
	defer keys.Close()
	ctx, quit := context.WithCancel(t.Context())
	ended := make(chan error, 1)
	go func() { ended <- run(ctx, m, tea.WithInput(screen), tea.WithOutput(io.Discard)) }()
	quit()
	select {
	case err := <-ended:
		if err != nil {
			t.Errorf("run() = %v", err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("muxon did not end")
	}
	if live := m.session.LiveProcesses(); len(live) != 0 {
		t.Errorf("%d processes still run", len(live))
	}
}
