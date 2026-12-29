// Package platform holds what the desktop app needs from the operating system.
package platform

import (
	"syscall"
	"unsafe"
)

// Alert shows a message without the app's own window and waits until the user
// closes it.
func Alert(title, text string) {
	const iconError = 0x10
	titlePtr, errTitle := syscall.UTF16PtrFromString(title)
	textPtr, errText := syscall.UTF16PtrFromString(text)
	if errTitle != nil || errText != nil {
		return
	}
	_, _, _ = syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(textPtr)), uintptr(unsafe.Pointer(titlePtr)), iconError) //nolint:gosec // G103: the strings live until the call returns
}
