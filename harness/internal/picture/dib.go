package picture

import (
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	"math/bits"
)

const (
	// bitmapFileHeader is the size of what a BMP file has in front of its DIB.
	bitmapFileHeader = 14

	// The sizes of the headers of a DIB: the first one, and those that also have the
	// masks of the colors and of the opacity.
	infoHeader  = 40
	colorHeader = 52
	alphaHeader = 56

	plainPixels      = 0
	maskedPixels     = 3
	maskedPixelsWith = 6
)

var errDamagedDIB = errors.New("the picture is damaged: it ends too early")

// dib is a device-independent bitmap, which is how Windows keeps a copied picture.
type dib struct {
	width, height int
	topDown       bool
	// depth is the bits for each pixel.
	depth   int
	palette []color.NRGBA
	// red, green, blue and alpha say which bits of a pixel are what.
	red, green, blue, alpha uint32
	pixels                  []byte
}

// DecodeDIB returns the picture in a Windows DIB, which is a BMP file without its first
// header. It reads the kinds that programs copy and that the decoder for BMP files does
// not, such as those with color masks and with 16 bits for a pixel.
func DecodeDIB(data []byte) (Picture, error) {
	bitmap, err := parseDIB(data)
	if err != nil {
		return Picture{}, err
	}
	return fit(bitmap.image(), 1)
}

func parseDIB(data []byte) (dib, error) {
	number := binary.LittleEndian.Uint32
	if len(data) < infoHeader || number(data) < infoHeader || uint64(number(data)) > uint64(len(data)) {
		return dib{}, ErrFormat
	}
	header := int(number(data))
	d := dib{width: int(int32(number(data[4:]))), height: int(int32(number(data[8:]))), depth: int(binary.LittleEndian.Uint16(data[14:]))} //nolint:gosec // G115: the height is signed
	if d.height < 0 {
		d.height, d.topDown = -d.height, true
	}
	if !fits(d.width, d.height) {
		return dib{}, tooLarge(d.width, d.height, int64(len(data)))
	}
	masks, err := d.findMasks(data[:header], data[header:], number(data[16:]))
	if err != nil {
		return dib{}, err
	}
	rest, err := d.findPalette(data[header+masks:], number(data[32:]))
	if err != nil {
		return dib{}, err
	}
	need := d.stride() * d.height
	if need <= 0 {
		return dib{}, tooLarge(d.width, d.height, int64(len(data)))
	}
	if masks == 0 && number(data[16:]) == maskedPixels && len(rest) >= need+12 && number(rest) == d.red && number(rest[4:]) == d.green && number(rest[8:]) == d.blue {
		rest = rest[12:]
	}
	if len(rest) < need {
		return dib{}, errDamagedDIB
	}
	d.pixels = rest[:need]
	return d, nil
}

// findMasks sets the color masks, and returns how many bytes they take after the header.
func (d *dib) findMasks(header, rest []byte, compression uint32) (int, error) {
	number := binary.LittleEndian.Uint32
	switch {
	case compression == plainPixels && d.depth == 16:
		d.red, d.green, d.blue = 0x7c00, 0x3e0, 0x1f
	case compression == plainPixels:
		d.red, d.green, d.blue = 0xff0000, 0xff00, 0xff
		if d.depth == 32 && len(header) >= alphaHeader {
			d.alpha = number(header[colorHeader:])
		}
	case compression != maskedPixels && compression != maskedPixelsWith, d.depth != 16 && d.depth != 32:
		return 0, ErrFormat
	case len(header) >= colorHeader:
		d.red, d.green, d.blue = number(header[infoHeader:]), number(header[infoHeader+4:]), number(header[infoHeader+8:])
		if len(header) >= alphaHeader {
			d.alpha = number(header[colorHeader:])
		}
	default:
		size := 12
		if compression == maskedPixelsWith {
			size = 16
		}
		if len(rest) < size {
			return 0, errDamagedDIB
		}
		d.red, d.green, d.blue = number(rest), number(rest[4:]), number(rest[8:])
		if size == 16 {
			d.alpha = number(rest[12:])
		}
		return size, nil
	}
	return 0, nil
}

// findPalette sets the palette, and returns what comes after it.
func (d *dib) findPalette(rest []byte, used uint32) ([]byte, error) {
	indexed := false
	switch d.depth {
	case 1, 4, 8:
		indexed = true
		if used == 0 {
			used = 1 << d.depth
		}
		if used > 1<<d.depth {
			return nil, ErrFormat
		}
	case 16, 24, 32:
	default:
		return nil, ErrFormat
	}
	if uint64(used)*4 > uint64(len(rest)) {
		return nil, errDamagedDIB
	}
	if indexed {
		d.palette = make([]color.NRGBA, 1<<d.depth)
		for i := range d.palette {
			d.palette[i].A = 0xff
		}
		for i := range int(used) {
			d.palette[i] = color.NRGBA{R: rest[4*i+2], G: rest[4*i+1], B: rest[4*i], A: 0xff}
		}
	}
	return rest[4*int(used):], nil
}

// stride is the bytes for each row, which are a multiple of four.
func (d *dib) stride() int { return (d.width*d.depth + 31) / 32 * 4 }

func (d *dib) image() image.Image {
	img := image.NewNRGBA(image.Rect(0, 0, d.width, d.height))
	red, green, blue, alpha := newChannel(d.red), newChannel(d.green), newChannel(d.blue), newChannel(d.alpha)
	seen := d.alpha == 0
	for y := range d.height {
		from := y
		if !d.topDown {
			from = d.height - 1 - y
		}
		row, out := d.pixels[from*d.stride():], img.Pix[y*img.Stride:]
		for x := range d.width {
			c := color.NRGBA{A: 0xff}
			if d.palette != nil {
				shift := 8 - d.depth - x*d.depth%8
				c = d.palette[int(row[x*d.depth/8]>>shift)&(1<<d.depth-1)]
			} else {
				pixel := d.pixel(row, x)
				c.R, c.G, c.B = red.of(pixel), green.of(pixel), blue.of(pixel)
				if d.alpha != 0 {
					c.A = alpha.of(pixel)
					seen = seen || c.A != 0
				}
			}
			out[4*x], out[4*x+1], out[4*x+2], out[4*x+3] = c.R, c.G, c.B, c.A
		}
	}
	if !seen {
		opaque(img)
	}
	return img
}

// opaque undoes the opacity of a picture that has none anywhere, because many programs
// leave it out rather than copy a picture that nobody can see.
func opaque(img *image.NRGBA) {
	for i := 3; i < len(img.Pix); i += 4 {
		img.Pix[i] = 0xff
	}
}

func (d *dib) pixel(row []byte, x int) uint32 {
	switch d.depth {
	case 16:
		return uint32(binary.LittleEndian.Uint16(row[2*x:]))
	case 24:
		return uint32(row[3*x]) | uint32(row[3*x+1])<<8 | uint32(row[3*x+2])<<16
	default:
		return binary.LittleEndian.Uint32(row[4*x:])
	}
}

// channel is a color in the bits of a pixel.
type channel struct {
	mask, most uint32
	shift      int
}

func newChannel(mask uint32) channel {
	shift := bits.TrailingZeros32(mask) % 32
	return channel{mask: mask, most: max(mask>>shift, 1), shift: shift}
}

func (c channel) of(pixel uint32) uint8 {
	return uint8(uint64((pixel&c.mask)>>c.shift) * 0xff / uint64(c.most)) //nolint:gosec // G115: at most 0xff
}
