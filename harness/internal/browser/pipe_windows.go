//go:build windows

package browser

import (
	"fmt"
	"os"
)

// pipeArgs tells the browser to take commands from in and to answer on out.
func pipeArgs(in, out *os.File) []string {
	return []string{"--remote-debugging-pipe", fmt.Sprintf("--remote-debugging-io-pipes=%d,%d", in.Fd(), out.Fd())}
}
