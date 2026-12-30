//go:build unix

package browser

import (
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
)

// checkNoProcess fails when a part of the browser still runs. All of them are in its
// process group.
func checkNoProcess(t *testing.T, p *subproc.Process) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := syscall.Kill(-p.State().Pid(), 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("a process of the browser is left (%v)", err)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}
