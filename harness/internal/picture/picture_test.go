package picture

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/image/bmp"
	"golang.org/x/image/tiff"
)

func save(t *testing.T, name string, data []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}

func encoded(t *testing.T, encode func(*bytes.Buffer) error) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := encode(&out); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

func TestReadKinds(t *testing.T) {
	img := image.NewPaletted(image.Rect(0, 0, 40, 20), color.Palette{color.White, color.Black})
	webp, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	for name, test := range map[string]struct {
		data          []byte
		width, height int
	}{
		"png":  {encoded(t, func(b *bytes.Buffer) error { return png.Encode(b, img) }), 40, 20},
		"jpeg": {encoded(t, func(b *bytes.Buffer) error { return jpeg.Encode(b, img, nil) }), 40, 20},
		"gif":  {encoded(t, func(b *bytes.Buffer) error { return gif.Encode(b, img, nil) }), 40, 20},
		"bmp":  {encoded(t, func(b *bytes.Buffer) error { return bmp.Encode(b, img) }), 40, 20},
		"tiff": {encoded(t, func(b *bytes.Buffer) error { return tiff.Encode(b, img, nil) }), 40, 20},
		"webp": {webp, 1, 1},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := Read(save(t, "picture.zorp", test.data))
			if err != nil || got.Width != test.width || got.Height != test.height {
				t.Fatalf("Read() = %d by %d, %v", got.Width, got.Height, err)
			}
			if size, err := png.DecodeConfig(bytes.NewReader(got.PNG)); err != nil || size.Width != test.width || size.Height != test.height {
				t.Errorf("the PNG has %+v, %v", size, err)
			}
		})
	}
}

func TestReadMakesPicturesSmall(t *testing.T) {
	noise := image.NewNRGBA(image.Rect(0, 0, 3000, 1000))
	random := rand.New(rand.NewPCG(1, 2))
	for i := range noise.Pix {
		noise.Pix[i] = byte(random.Uint32())
	}
	file := save(t, "a.png", encoded(t, func(b *bytes.Buffer) error { return png.Encode(b, noise) }))
	got, err := Read(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.PNG) > MaxBytes || got.Width > MaxSide || got.Width < 300 || got.Width/got.Height != 3 {
		t.Errorf("Read() = %d by %d with %d bytes", got.Width, got.Height, len(got.PNG))
	}
}

func TestReadRefuses(t *testing.T) {
	whole := encoded(t, func(b *bytes.Buffer) error { return png.Encode(b, image.NewGray(image.Rect(0, 0, 90, 90))) })
	huge := encoded(t, func(b *bytes.Buffer) error { return gif.Encode(b, image.NewGray(image.Rect(0, 0, 9, 9)), nil) })
	copy(huge[6:], "\xFF\xFF\xFF\xFF")
	for name, test := range map[string]struct {
		file   string
		format bool
	}{
		"text":    {save(t, "a.png", []byte("hello")), true},
		"empty":   {save(t, "a.png", nil), true},
		"damaged": {save(t, "a.png", whole[:60]), false},
		"huge":    {save(t, "a.png", huge), false},
		"folder":  {t.TempDir(), false},
		"missing": {filepath.Join(t.TempDir(), "a.png"), false},
	} {
		if _, err := Read(test.file); err == nil || errors.Is(err, ErrFormat) != test.format {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// photo is a JPEG whose left half is black, with an orientation in its Exif data.
func photo(t *testing.T, turned uint16, order binary.AppendByteOrder, mark string) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, 64, 32))
	for y := range 32 {
		for x := 32; x < 64; x++ {
			img.SetGray(x, y, color.Gray{Y: 255})
		}
	}
	plain := encoded(t, func(b *bytes.Buffer) error { return jpeg.Encode(b, img, nil) })
	exif := append([]byte("Exif\x00\x00"), mark...)
	exif = order.AppendUint16(exif, 42)
	exif = order.AppendUint32(exif, 8)
	exif = order.AppendUint16(exif, 1)
	exif = order.AppendUint16(exif, orientationTag)
	exif = order.AppendUint16(exif, 3)
	exif = order.AppendUint32(exif, 1)
	exif = order.AppendUint16(exif, turned)
	exif = append(exif, 0, 0, 0, 0, 0, 0)
	out := append([]byte{}, plain[:2]...)
	out = append(out, 0xFF, 0xE1)
	out = binary.BigEndian.AppendUint16(out, uint16(len(exif)+2))
	out = append(out, exif...)
	return append(out, plain[2:]...)
}

func TestPhotosAreUpright(t *testing.T) {
	// dark is the side on which the black half has to be.
	for turned, dark := range map[uint16]string{0: "left", 1: "left", 2: "right", 3: "right", 4: "left", 5: "top", 6: "top", 7: "bottom", 8: "bottom", 9: "left"} {
		for _, order := range []struct {
			binary.AppendByteOrder
			mark string
		}{{binary.LittleEndian, "II"}, {binary.BigEndian, "MM"}} {
			got, err := Read(save(t, "a.jpg", photo(t, turned, order.AppendByteOrder, order.mark)))
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(got.PNG))
			if err != nil {
				t.Fatal(err)
			}
			at := map[string]image.Point{
				"left": {4, got.Height / 2}, "right": {got.Width - 4, got.Height / 2}, "top": {got.Width / 2, 4}, "bottom": {got.Width / 2, got.Height - 4},
			}
			for side, p := range at {
				red, _, _, _ := img.At(p.X, p.Y).RGBA()
				if side == dark && red > 0x4000 {
					t.Errorf("orientation %d %s: the %s side is not black", turned, order.mark, side)
				}
			}
			if upright := dark == "top" || dark == "bottom"; upright != (got.Height > got.Width) {
				t.Errorf("orientation %d: %d by %d", turned, got.Width, got.Height)
			}
		}
	}
}

func FuzzOrientation(f *testing.F) {
	f.Add([]byte("\xFF\xD8\xFF\xE1\x00\x10Exif\x00\x00II*\x00\xFF\xFF\xFF\xFF"))
	f.Add([]byte("\xFF\xD8\xFF\xE1\x00\x01"))
	f.Fuzz(func(t *testing.T, data []byte) {
		if got := orientation(data); got < 1 || got > 8 {
			t.Errorf("orientation() = %d", got)
		}
	})
}
