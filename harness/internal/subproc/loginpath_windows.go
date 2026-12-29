//go:build windows

package subproc

import "context"

// AdoptLoginPath does nothing on Windows, where every program gets the user's PATH.
func AdoptLoginPath(context.Context) error { return nil }
