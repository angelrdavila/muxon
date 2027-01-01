package clipboard

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/angelrdavila/muxon/harness/internal/picture"
)

func TestChoose(t *testing.T) {
	const text, locale = 13, 16
	denied := errors.New("zorp")
	for name, tt := range map[string]struct {
		kinds []uintptr
		want  Content
		err   error
	}{
		"text":              {kinds: []uintptr{text, locale}},
		"the first bitmap":  {kinds: []uintptr{text, kindDIBV5, kindDIB}, want: Content{Bitmap: []byte("17")}},
		"files come first":  {kinds: []uintptr{kindDIB, kindFiles}, want: Content{Files: []string{"a.png"}}},
		"the next one":      {kinds: []uintptr{99, kindDIB}, want: Content{Bitmap: []byte("8")}},
		"nothing but fails": {kinds: []uintptr{kindDIBV5 + 100, 17}, err: denied},
	} {
		got, err := choose(tt.kinds, func(kind uintptr) ([]byte, error) {
			switch {
			case tt.err != nil:
				return nil, tt.err
			case kind == kindFiles:
				return dropFiles(true, "a.png"), nil
			case kind == kindDIB:
				return []byte("8"), nil
			default:
				return []byte("17"), nil
			}
		})
		if !slices.Equal(got.Files, tt.want.Files) || string(got.Bitmap) != string(tt.want.Bitmap) || !errors.Is(err, tt.err) {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
	}
}

func TestLockedClipboard(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := waitOpen(ctx, func() bool { return false }); !errors.Is(err, errLocked) {
		t.Errorf("waitOpen() = %v", err)
	}
	tries := 0
	if err := waitOpen(t.Context(), func() bool { tries++; return tries == 3 }); err != nil || tries != 3 {
		t.Errorf("waitOpen() = %v after %d tries", err, tries)
	}
}

const ownStation = "MUXON_TEST_STATION"

// TestWindowsClipboard uses the real calls of Windows on a clipboard that is not the one
// of the user: each window station has its own, and a child of this test makes a new one.
func TestWindowsClipboard(t *testing.T) {
	if os.Getenv(ownStation) == "" {
		self, err := os.Executable()
		if err != nil {
			t.Fatal(err)
		}
		child := exec.Command(self, "-test.run=^TestWindowsClipboard$", "-test.v")
		child.Env = append(os.Environ(), ownStation+"=1")
		out, err := child.CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if strings.Contains(string(out), "--- SKIP") {
			t.Skipf("%s", out)
		}
		return
	}
	runtime.LockOSThread()
	enterOwnStation(t)

	empty(t)
	if got, err := Read(t.Context()); err != nil || got.Files != nil || got.Image != nil || got.Bitmap != nil {
		t.Errorf("an empty clipboard has %+v, %v", got, err)
	}
	put(t, 13, []byte("h\x00i\x00\x00\x00"))
	if got, err := Read(t.Context()); err != nil || got.Files != nil || got.Image != nil || got.Bitmap != nil {
		t.Errorf("text gives %+v, %v", got, err)
	}
	put(t, kindFiles, dropFiles(true, `C:\a b\ü.png`, `C:\c`))
	if got, err := Read(t.Context()); err != nil || !slices.Equal(got.Files, []string{`C:\a b\ü.png`, `C:\c`}) {
		t.Errorf("files give %+v, %v", got, err)
	}
	name, _ := windows.UTF16PtrFromString("PNG")
	png, _, _ := user32.NewProc("RegisterClipboardFormatW").Call(uintptr(unsafe.Pointer(name)))
	put(t, png, []byte("\x89PNG 12345678"))
	if got, err := Read(t.Context()); err != nil || !strings.HasPrefix(string(got.Image), "\x89PNG 12345678") {
		t.Errorf("a PNG gives %+v, %v", got, err)
	}

	pixels := make([]byte, 0, 4*4*2)
	for range 4 * 2 {
		pixels = append(pixels, 10, 20, 200, 0)
	}
	bitmap, _, err := windows.NewLazySystemDLL("gdi32.dll").NewProc("CreateBitmap").Call(4, 2, 1, 32, uintptr(unsafe.Pointer(&pixels[0])))
	if bitmap == 0 {
		t.Fatal(err)
	}
	const kindBitmap = 2
	putHandle(t, kindBitmap, bitmap)
	got, failed := Read(t.Context())
	if failed != nil || len(got.Bitmap) < 40 {
		t.Fatalf("a bitmap gives %+v, %v", got, failed)
	}
	if read, err := picture.DecodeDIB(got.Bitmap); err != nil || read.Width != 4 || read.Height != 2 {
		t.Errorf("DecodeDIB() = %d by %d, %v", read.Width, read.Height, err)
	}
}

// empty removes what an earlier run left, because Windows can keep the station for the next.
func empty(t *testing.T) {
	t.Helper()
	if opened, _, err := openClipboard.Call(0); opened == 0 {
		t.Fatal(err)
	}
	defer func() { _, _, _ = closeClipboard.Call() }()
	if emptied, _, err := user32.NewProc("EmptyClipboard").Call(); emptied == 0 {
		t.Fatal(err)
	}
}

// enterOwnStation moves this process to a window station that nobody else uses. It skips
// the test if that fails, before anything touches a clipboard.
func enterOwnStation(t *testing.T) {
	t.Helper()
	current := user32.NewProc("GetProcessWindowStation")
	before, _, _ := current.Call()
	const allAccess = 0x37f
	station, _, err := user32.NewProc("CreateWindowStationW").Call(0, 0, allAccess, 0)
	if station == 0 {
		t.Skipf("no window station: %v", err)
	}
	if moved, _, err := user32.NewProc("SetProcessWindowStation").Call(station); moved == 0 {
		t.Skipf("can't use the window station: %v", err)
	}
	after, _, _ := current.Call()
	const nameOf = 2
	var name [128]uint16
	named, _, _ := user32.NewProc("GetUserObjectInformationW").Call(after, nameOf, uintptr(unsafe.Pointer(&name[0])), unsafe.Sizeof(name), 0)
	if station := windows.UTF16ToString(name[:]); after == before || named == 0 || strings.EqualFold(station, "WinSta0") {
		t.Skipf("still in the window station of the user: %q", station)
	}
}

func put(t *testing.T, kind uintptr, data []byte) {
	t.Helper()
	const moveable = 2
	handle, _, err := kernel32.NewProc("GlobalAlloc").Call(moveable, uintptr(len(data)))
	if handle == 0 {
		t.Fatal(err)
	}
	at, _, _ := globalLock.Call(handle)
	_, _, _ = moveMemory.Call(at, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	_, _, _ = globalUnlock.Call(handle)
	putHandle(t, kind, handle)
}

func putHandle(t *testing.T, kind, handle uintptr) {
	t.Helper()
	empty(t)
	if opened, _, err := openClipboard.Call(0); opened == 0 {
		t.Fatal(err)
	}
	defer func() { _, _, _ = closeClipboard.Call() }()
	if set, _, err := user32.NewProc("SetClipboardData").Call(kind, handle); set == 0 {
		t.Fatal(err)
	}
}
