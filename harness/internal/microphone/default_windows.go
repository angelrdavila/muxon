package microphone

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync/atomic"
	"unsafe"

	"golang.org/x/sys/windows"
)

// The numbers that Windows uses for recording.
const (
	anyDevice     = 0xffffffff
	formatPCM     = 1
	onlyAsk       = 0x1
	signalEvent   = 0x50000
	bufferDone    = 0x1
	noDevice      = 2
	noDriver      = 6
	pieces        = 10
	pieceBytes    = Rate * sampleBytes / 10
	waitMillis    = 100
	maxErrorChars = 256
)

var (
	winmm           = windows.NewLazySystemDLL("winmm.dll")
	waveOpen        = winmm.NewProc("waveInOpen")
	wavePrepare     = winmm.NewProc("waveInPrepareHeader")
	waveUnprepare   = winmm.NewProc("waveInUnprepareHeader")
	waveAdd         = winmm.NewProc("waveInAddBuffer")
	waveStart       = winmm.NewProc("waveInStart")
	waveReset       = winmm.NewProc("waveInReset")
	waveClose       = winmm.NewProc("waveInClose")
	waveErrorText   = winmm.NewProc("waveInGetErrorTextW")
	errNoMicrophone = errors.New("there is no microphone. Connect one, or check in the privacy settings of Windows that desktop apps may use it")
)

// waveFormat is WAVEFORMATEX.
type waveFormat struct {
	tag, channels           uint16
	rate, bytesPerSecond    uint32
	blockBytes, bits, extra uint16
}

// waveHeader is WAVEHDR.
type waveHeader struct {
	data             uintptr
	length, recorded uint32
	user             uintptr
	flags, loops     uint32
	next, reserved   uintptr
}

var speechFormat = waveFormat{
	tag: formatPCM, channels: 1, rate: Rate, bytesPerSecond: Rate * sampleBytes, blockBytes: sampleBytes, bits: 8 * sampleBytes,
}

func openDefault() (source, error) {
	if remote(os.Getenv) {
		return nil, errRemote
	}
	code, _, _ := waveOpen.Call(0, anyDevice, uintptr(unsafe.Pointer(&speechFormat)), 0, 0, onlyAsk) //nolint:gosec // G103: Windows takes a pointer
	if err := waveError(code); err != nil {
		return nil, err
	}
	return recordWave, nil
}

func waveError(code uintptr) error {
	switch code {
	case 0:
		return nil
	case noDevice, noDriver:
		return errNoMicrophone
	}
	var text [maxErrorChars]uint16
	_, _, _ = waveErrorText.Call(code, uintptr(unsafe.Pointer(&text[0])), maxErrorChars) //nolint:gosec // G103: Windows takes a pointer
	return fmt.Errorf("the microphone can't be used (Windows error %d): %s", code, windows.UTF16ToString(text[:]))
}

// recordWave records with the default microphone. Windows fills a ring of buffers, and each
// one goes back to it once its samples are passed on.
func recordWave(ctx context.Context, add func([]byte)) (err error) {
	filled, err := windows.CreateEvent(nil, 0, 0, nil)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(filled) }()
	var device uintptr
	code, _, _ := waveOpen.Call(uintptr(unsafe.Pointer(&device)), anyDevice, uintptr(unsafe.Pointer(&speechFormat)), uintptr(filled), 0, signalEvent) //nolint:gosec // G103: Windows takes a pointer
	if err := waveError(code); err != nil {
		return err
	}
	defer func() { _, _, _ = waveClose.Call(device) }()

	var pinned runtime.Pinner
	defer pinned.Unpin()
	var (
		headers [pieces]*waveHeader
		buffers [pieces][]byte
	)
	on := func(call *windows.LazyProc, header *waveHeader) error {
		code, _, _ := call.Call(device, uintptr(unsafe.Pointer(header)), unsafe.Sizeof(*header)) //nolint:gosec // G103: Windows takes a pointer
		return waveError(code)
	}
	defer func() {
		_, _, _ = waveReset.Call(device)
		for _, header := range headers {
			if header != nil {
				_ = on(waveUnprepare, header)
			}
		}
	}()
	for i := range headers {
		buffers[i] = make([]byte, pieceBytes)
		header := &waveHeader{length: pieceBytes}
		pinned.Pin(&buffers[i][0])
		pinned.Pin(header)
		header.data = uintptr(unsafe.Pointer(&buffers[i][0])) //nolint:gosec // G103: Windows takes a pointer
		if err := on(wavePrepare, header); err != nil {
			return err
		}
		headers[i] = header
		if err := on(waveAdd, header); err != nil {
			return err
		}
	}
	code, _, _ = waveStart.Call(device)
	if err := waveError(code); err != nil {
		return err
	}

	take := func(i int) bool {
		if atomic.LoadUint32(&headers[i].flags)&bufferDone == 0 {
			return false
		}
		add(buffers[i][:min(headers[i].recorded, pieceBytes)])
		return true
	}
	next := 0
	for ctx.Err() == nil {
		if _, err := windows.WaitForSingleObject(filled, waitMillis); err != nil {
			return err
		}
		for take(next) {
			if err := on(waveAdd, headers[next]); err != nil {
				return err
			}
			next = (next + 1) % pieces
		}
	}
	_, _, _ = waveReset.Call(device)
	for i := range pieces {
		take((next + i) % pieces)
	}
	return nil
}
