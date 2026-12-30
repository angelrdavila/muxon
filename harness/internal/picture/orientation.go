package picture

import (
	"bytes"
	"encoding/binary"
	"image"
)

// orientationTag says in the Exif data of a photo how the camera was held.
const orientationTag = 0x0112

// orientation returns how a JPEG has to be turned to be upright, as a number from 1 to 8
// that Exif defines. It is 1, which means not at all, when the file does not say.
func orientation(jpeg []byte) int {
	for at := 2; at+4 <= len(jpeg) && jpeg[at] == 0xFF; {
		kind, size := jpeg[at+1], int(binary.BigEndian.Uint16(jpeg[at+2:]))
		end := at + 2 + size
		if kind == 0xDA || size < 2 || end > len(jpeg) {
			break
		}
		if exif, ok := bytes.CutPrefix(jpeg[at+4:end], []byte("Exif\x00\x00")); ok && kind == 0xE1 {
			return exifOrientation(exif)
		}
		at = end
	}
	return 1
}

func exifOrientation(exif []byte) int {
	if len(exif) < 8 {
		return 1
	}
	var order binary.ByteOrder = binary.BigEndian
	if exif[0] == 'I' {
		order = binary.LittleEndian
	}
	at := int64(order.Uint32(exif[4:]))
	if at+2 > int64(len(exif)) {
		return 1
	}
	count := int(order.Uint16(exif[at:]))
	for entry := exif[at+2:]; count > 0 && len(entry) >= 12; count, entry = count-1, entry[12:] {
		if order.Uint16(entry) != orientationTag {
			continue
		}
		if turned := int(order.Uint16(entry[8:])); turned >= 1 && turned <= 8 {
			return turned
		}
		break
	}
	return 1
}

// upright turns and mirrors a picture that has an orientation of Exif.
func upright(img *image.NRGBA, turned int) *image.NRGBA {
	if turned <= 1 || turned > 8 {
		return img
	}
	width, height := img.Bounds().Dx(), img.Bounds().Dy()
	size := image.Rect(0, 0, width, height)
	if turned >= 5 {
		size = image.Rect(0, 0, height, width)
	}
	out := image.NewNRGBA(size)
	for y := range height {
		for x := range width {
			toX, toY := x, y
			switch turned {
			case 2:
				toX = width - 1 - x
			case 3:
				toX, toY = width-1-x, height-1-y
			case 4:
				toY = height - 1 - y
			case 5:
				toX, toY = y, x
			case 6:
				toX, toY = height-1-y, x
			case 7:
				toX, toY = height-1-y, width-1-x
			case 8:
				toX, toY = y, width-1-x
			}
			out.SetNRGBA(toX, toY, img.NRGBAAt(x, y))
		}
	}
	return out
}
