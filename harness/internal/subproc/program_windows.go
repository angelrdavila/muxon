package subproc

import (
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

var assocIsDangerous = windows.NewLazySystemDLL("shlwapi.dll").NewProc("AssocIsDangerous")

// isProgram asks Windows whether it can be dangerous to open files with this extension, which
// covers programs, scripts and shortcuts.
func isProgram(path string) (bool, error) {
	ext := filepath.Ext(path)
	if ext == "" {
		return false, nil
	}
	name, err := windows.UTF16PtrFromString(ext)
	if err != nil {
		return false, err
	}
	if err := assocIsDangerous.Find(); err != nil {
		return false, err
	}
	dangerous, _, _ := assocIsDangerous.Call(uintptr(unsafe.Pointer(name)))
	return dangerous != 0, nil
}
