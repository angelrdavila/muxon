package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// takeSequences makes the console understand control sequences.
func takeSequences() error {
	console := windows.Handle(os.Stdout.Fd())
	var mode uint32
	if err := windows.GetConsoleMode(console, &mode); err != nil {
		return err
	}
	return windows.SetConsoleMode(console, mode|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
}
