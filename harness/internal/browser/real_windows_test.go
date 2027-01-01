//go:build windows

package browser

import (
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// checkNoProcess relies on the profile here: Windows does not delete a file that a part
// of the browser still has open.
func checkNoProcess(*testing.T, *subproc.Process) {}
