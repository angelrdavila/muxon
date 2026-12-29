//go:build !windows

// Package platform holds what the desktop app needs from the operating system.
package platform

import (
	"fmt"
	"os"
)

// Alert shows a message without the app's own window.
func Alert(title, text string) {
	fmt.Fprintf(os.Stderr, "%s\n\n%s\n", title, text)
}
