package clipboard

import (
	"context"
	"fmt"
	"runtime"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The numbers that Windows gives to kinds of content. Programs register others by name,
// from firstNamed on.
const (
	kindDIB    = 8
	kindFiles  = 15
	kindDIBV5  = 17
	firstNamed = 0xc000
)

// openWait bounds the wait for another program that has the clipboard open.
const openWait = time.Second

var (
	user32           = windows.NewLazySystemDLL("user32.dll")
	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	enumFormats      = user32.NewProc("EnumClipboardFormats")
	formatName       = user32.NewProc("GetClipboardFormatNameW")
	getClipboardData = user32.NewProc("GetClipboardData")

	kernel32     = windows.NewLazySystemDLL("kernel32.dll")
	globalSize   = kernel32.NewProc("GlobalSize")
	globalLock   = kernel32.NewProc("GlobalLock")
	globalUnlock = kernel32.NewProc("GlobalUnlock")
	moveMemory   = kernel32.NewProc("RtlMoveMemory")
)

// readWindows waits for the clipboard on another goroutine, because Windows has no way to
// stop waiting for the program that the content is from.
func readWindows(ctx context.Context) (Content, error) {
	type answer struct {
		content Content
		err     error
	}
	got := make(chan answer, 1)
	go func() {
		content, err := readNative(ctx)
		got <- answer{content, err}
	}()
	select {
	case a := <-got:
		return a.content, a.err
	case <-ctx.Done():
		return Content{}, ctx.Err()
	}
}

func readNative(ctx context.Context) (Content, error) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	err := waitOpen(ctx, func() bool {
		opened, _, _ := openClipboard.Call(0)
		return opened != 0
	})
	if err != nil {
		return Content{}, err
	}
	defer func() { _, _, _ = closeClipboard.Call() }()
	return choose(offered(), take)
}

// waitOpen tries to open the clipboard until another program is done with it.
func waitOpen(ctx context.Context, open func() bool) error {
	for end := time.Now().Add(openWait); !open(); time.Sleep(5 * time.Millisecond) {
		if ctx.Err() != nil || time.Now().After(end) {
			return errLocked
		}
	}
	return nil
}

// offered lists the kinds of the content, the best one first.
func offered() []uintptr {
	var kinds []uintptr
	for kind, _, _ := enumFormats.Call(0); kind != 0; kind, _, _ = enumFormats.Call(kind) {
		kinds = append(kinds, kind)
	}
	return kinds
}

// choose takes the copied files, or else the picture. A PNG comes before a bitmap, which
// often has lost its opacity.
func choose(kinds []uintptr, take func(kind uintptr) ([]byte, error)) (Content, error) {
	var files, png, bitmap []uintptr
	for _, kind := range kinds {
		switch {
		case kind == kindFiles:
			files = append(files, kind)
		case kind == kindDIB || kind == kindDIBV5:
			bitmap = append(bitmap, kind)
		case isPNG(kind):
			png = append(png, kind)
		}
	}
	var failed error
	for _, kind := range append(append(files, png...), bitmap...) {
		data, err := take(kind)
		if err != nil {
			failed = err
			continue
		}
		switch kind {
		case kindFiles:
			if list := parseDropFiles(data); len(list) > 0 {
				return Content{Files: list}, nil
			}
		case kindDIB, kindDIBV5:
			return Content{Bitmap: data}, nil
		default:
			return Content{Image: data}, nil
		}
	}
	return Content{}, failed
}

func isPNG(kind uintptr) bool {
	if kind < firstNamed {
		return false
	}
	var name [64]uint16
	_, _, _ = formatName.Call(kind, uintptr(unsafe.Pointer(&name[0])), uintptr(len(name)))
	switch windows.UTF16ToString(name[:]) {
	case "PNG", "image/png":
		return true
	default:
		return false
	}
}

// take copies the content of one kind out of the open clipboard.
func take(kind uintptr) ([]byte, error) {
	handle, _, err := getClipboardData.Call(kind)
	if handle == 0 {
		return nil, fmt.Errorf("read the clipboard: %w", err)
	}
	return copyGlobal(handle)
}

// copyGlobal copies a block of global memory, which belongs to the system.
func copyGlobal(handle uintptr) ([]byte, error) {
	size, _, err := globalSize.Call(handle)
	if size == 0 {
		return nil, fmt.Errorf("read the clipboard: %w", err)
	}
	if size > maxData {
		return nil, errLarge
	}
	at, _, err := globalLock.Call(handle)
	if at == 0 {
		return nil, fmt.Errorf("read the clipboard: %w", err)
	}
	defer func() { _, _, _ = globalUnlock.Call(handle) }()
	data := make([]byte, size)
	_, _, _ = moveMemory.Call(uintptr(unsafe.Pointer(&data[0])), at, size)
	return data, nil
}
