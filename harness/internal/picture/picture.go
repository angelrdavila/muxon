// Package picture turns the picture files of a user into pictures that every model takes.
package picture

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"os"

	_ "golang.org/x/image/bmp"
	"golang.org/x/image/draw"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

const (
	// MaxSide bounds the width and the height of a picture for a model in pixels, and
	// MaxBytes its size. Models scale a larger one down or refuse it.
	MaxSide  = 1500
	MaxBytes = 3 << 20

	// maxFile and maxPixels bound what [Read] loads into memory.
	maxFile   = 64 << 20
	maxPixels = 1 << 26
)

// ErrFormat means that a file is no picture, or one of a kind that muxon can't read.
var ErrFormat = errors.New("muxon can't read it as a picture. PNG, JPEG, GIF, WebP, BMP and TIFF work")

// Picture is a picture that is small enough for a model.
type Picture struct {
	PNG []byte
	// Width and Height are in pixels.
	Width, Height int
}

// Read returns the picture in a file, whatever the name of the file says. It is upright,
// scaled down if it is too large, and only the first one of an animation. The error is
// [ErrFormat] when the content is no picture that muxon knows.
func Read(file string) (Picture, error) {
	// Opening a pipe can block, so what it is comes first.
	info, err := os.Stat(file)
	if err != nil {
		return Picture{}, err
	}
	if !info.Mode().IsRegular() {
		return Picture{}, fmt.Errorf("%s is not a file", file)
	}
	f, err := os.Open(file)
	if err != nil {
		return Picture{}, err
	}
	defer func() { _ = f.Close() }()
	size, format, err := image.DecodeConfig(f)
	if err != nil {
		return Picture{}, ErrFormat
	}
	if info.Size() > maxFile || size.Width <= 0 || size.Height <= 0 || size.Width > maxPixels/size.Height {
		return Picture{}, fmt.Errorf("a picture of %d by %d pixels and %d MB is too large", size.Width, size.Height, info.Size()>>20)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return Picture{}, err
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile))
	if err != nil {
		return Picture{}, err
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return Picture{}, fmt.Errorf("the picture is damaged: %w", err)
	}
	turned := 1
	if format == "jpeg" {
		turned = orientation(data)
	}
	return fit(img, turned)
}

// fit scales a picture down until a model takes it, and turns it upright.
func fit(img image.Image, turned int) (Picture, error) {
	bounds := img.Bounds()
	scale := min(1, MaxSide/float64(max(bounds.Dx(), bounds.Dy())))
	for {
		width, height := max(1, int(float64(bounds.Dx())*scale)), max(1, int(float64(bounds.Dy())*scale))
		small := image.NewNRGBA(image.Rect(0, 0, width, height))
		if scale == 1 {
			draw.Draw(small, small.Bounds(), img, bounds.Min, draw.Src)
		} else {
			draw.CatmullRom.Scale(small, small.Bounds(), img, bounds, draw.Src, nil)
		}
		small = upright(small, turned)
		var out bytes.Buffer
		if err := png.Encode(&out, small); err != nil {
			return Picture{}, err
		}
		if out.Len() <= MaxBytes {
			return Picture{PNG: out.Bytes(), Width: small.Bounds().Dx(), Height: small.Bounds().Dy()}, nil
		}
		scale *= Shrink(out.Len())
	}
}

// Shrink returns by how much to scale a picture of so many bytes, which are more than
// [MaxBytes], so that it soon is small enough.
func Shrink(size int) float64 {
	return min(max(MaxBytes/float64(size), 0.25), 0.8)
}
