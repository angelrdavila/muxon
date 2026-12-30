//go:build unix

package browser

import "os"

// pipeArgs tells the browser to take commands from in and to answer on out. They are its
// descriptors 3 and 4.
func pipeArgs(_, _ *os.File) []string { return []string{"--remote-debugging-pipe"} }
