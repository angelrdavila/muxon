//go:build windows

package subproc

import (
	"strings"
	"testing"
)

func TestCommandHidesItsWindow(t *testing.T) {
	old := hasConsole
	t.Cleanup(func() { hasConsole = old })
	for _, console := range []bool{true, false} {
		hasConsole = func() bool { return console }
		cmd := Command(t.Context(), "cmd", "/C", "echo", "hello")
		setProcessGroup(cmd)
		if hidden := cmd.SysProcAttr.CreationFlags&createNoWindow != 0; hidden == console {
			t.Errorf("console %t: hidden %t", console, hidden)
		}
		if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != "hello" {
			t.Errorf("console %t: output %q, %v", console, out, err)
		}
	}
}
