//go:build !windows

package microphone

import (
	"os"
	"runtime"
)

func openDefault() (source, error) { return openFirst(runtime.GOOS, os.Getenv) }
