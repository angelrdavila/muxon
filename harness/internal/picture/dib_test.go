package picture

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image/color"
	"image/png"
	"slices"
	"testing"
)

// testDIB is a DIB with one row after the other in pixels. A header longer than the first
// one has the masks.
func testDIB(header, width, height, depth int, compression uint32, masks []uint32, pixels []byte) []byte {
	data := make([]byte, header)
	put := binary.LittleEndian.PutUint32
	put(data, uint32(header))
	put(data[4:], uint32(int32(width)))
	put(data[8:], uint32(int32(height)))
	binary.LittleEndian.PutUint16(data[12:], 1)
	binary.LittleEndian.PutUint16(data[14:], uint16(depth))
	put(data[16:], compression)
	if header > infoHeader {
		for i, mask := range masks {
			put(data[infoHeader+4*i:], mask)
		}
	} else {
		for _, mask := range masks {
			data = binary.LittleEndian.AppendUint32(data, mask)
		}
	}
	return append(data, pixels...)
}

func TestDecodeDIB(t *testing.T) {
	const v5 = 124
	red, blue := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 0, 255, 255}
	half := color.NRGBA{255, 0, 0, 128}
	masks := []uint32{0xff0000, 0xff00, 0xff}
	withAlpha := append(slices.Clip(masks), 0xff000000)
	masksAgain := []byte{0, 0, 255, 0, 0, 255, 0, 0, 255, 0, 0, 0}
	palette := []byte{0, 0, 255, 0, 255, 0, 0, 0}
	for name, tt := range map[string]struct {
		data []byte
		// want has the rows from the top.
		want []color.NRGBA
	}{
		"32 bits without opacity": {testDIB(40, 2, 1, 32, 0, nil, []byte{0, 0, 255, 0, 255, 0, 0, 9}), []color.NRGBA{red, blue}},
		"rows from the bottom":    {testDIB(40, 1, 2, 32, 0, nil, []byte{255, 0, 0, 0, 0, 0, 255, 0}), []color.NRGBA{red, blue}},
		"rows from the top":       {testDIB(40, 1, -2, 32, 0, nil, []byte{0, 0, 255, 0, 255, 0, 0, 0}), []color.NRGBA{red, blue}},
		"masks after the header":  {testDIB(40, 2, 1, 32, 3, masks, []byte{0, 0, 255, 0, 255, 0, 0, 0}), []color.NRGBA{red, blue}},
		"swapped masks":           {testDIB(40, 2, 1, 32, 3, []uint32{0xff, 0xff00, 0xff0000}, []byte{255, 0, 0, 0, 0, 0, 255, 0}), []color.NRGBA{red, blue}},
		"v5 with opacity":         {testDIB(v5, 2, 1, 32, 3, withAlpha, []byte{0, 0, 255, 128, 255, 0, 0, 255}), []color.NRGBA{half, blue}},
		"v5 with empty opacity":   {testDIB(v5, 2, 1, 32, 3, withAlpha, []byte{0, 0, 255, 0, 255, 0, 0, 0}), []color.NRGBA{red, blue}},
		"v5 without opacity":      {testDIB(v5, 2, 1, 32, 3, masks, []byte{0, 0, 255, 0, 255, 0, 0, 0}), []color.NRGBA{red, blue}},
		"v5 with masks twice":     {testDIB(v5, 2, 1, 32, 3, masks, append(slices.Clip(masksAgain), 0, 0, 255, 0, 255, 0, 0, 0)), []color.NRGBA{red, blue}},
		"24 bits":                 {testDIB(40, 2, 1, 24, 0, nil, []byte{0, 0, 255, 255, 0, 0, 0, 0}), []color.NRGBA{red, blue}},
		"16 bits":                 {testDIB(40, 2, 1, 16, 0, nil, []byte{0, 0x7c, 0x1f, 0}), []color.NRGBA{red, blue}},
		"16 bits with masks":      {testDIB(40, 2, 1, 16, 3, []uint32{0xf800, 0x7e0, 0x1f}, []byte{0, 0xf8, 0x1f, 0}), []color.NRGBA{red, blue}},
		"more than needed":        {testDIB(40, 1, 1, 32, 0, nil, []byte{0, 0, 255, 0, 1, 2, 3, 4, 5, 6, 7, 8}), []color.NRGBA{red}},
	} {
		t.Run(name, func(t *testing.T) {
			check(t, tt.data, tt.want)
			check(t, append([]byte("BM\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"), tt.data...), nil)
		})
	}
	one := testDIB(40, 2, 1, 1, 0, nil, append(slices.Clip(palette), 0x40, 0, 0, 0))
	check(t, one, []color.NRGBA{red, blue})
	eight := testDIB(40, 2, 1, 8, 0, nil, append(slices.Clip(palette), 0, 1, 0, 0))
	eight[32] = 2
	check(t, eight, []color.NRGBA{red, blue})
}

// check decodes a DIB, or with no colors to compare a BMP file.
func check(t *testing.T, data []byte, want []color.NRGBA) {
	t.Helper()
	decode := DecodeDIB
	if want == nil {
		decode = Decode
	}
	got, err := decode(data)
	if err != nil {
		t.Fatal(err)
	}
	if want == nil {
		return
	}
	img, err := png.Decode(bytes.NewReader(got.PNG))
	if err != nil {
		t.Fatal(err)
	}
	if len(want) != got.Width*got.Height {
		t.Fatalf("%d by %d pixels", got.Width, got.Height)
	}
	for i, each := range want {
		if color.NRGBAModel.Convert(img.At(i%got.Width, i/got.Width)) != each {
			t.Errorf("pixel %d is %v, want %v", i, img.At(i%got.Width, i/got.Width), each)
		}
	}
}

func TestDecodeDIBRefuses(t *testing.T) {
	whole := testDIB(40, 2, 2, 32, 0, nil, make([]byte, 16))
	palette := testDIB(40, 1, 1, 8, 0, nil, make([]byte, 20))
	tooMany := testDIB(40, 1, 1, 8, 0, nil, make([]byte, 2000))
	binary.LittleEndian.PutUint32(tooMany[32:], 257)
	most := testDIB(40, 1, 1, 24, 0, nil, make([]byte, 20))
	binary.LittleEndian.PutUint32(most[32:], 0xffffffff)
	longHeader := slices.Clone(whole)
	binary.LittleEndian.PutUint32(longHeader, 0xffffffff)
	for name, tt := range map[string]struct {
		data   []byte
		format bool
	}{
		"nothing":           {nil, true},
		"text":              {bytes.Repeat([]byte("hello "), 20), true},
		"a header too long": {longHeader, true},
		"cut":               {whole[:len(whole)-1], false},
		"no masks":          {testDIB(40, 1, 1, 32, 3, nil, make([]byte, 4)), false},
		"no palette":        {palette, false},
		"palette too long":  {tooMany, true},
		"palette past end":  {most, false},
		"compressed":        {testDIB(40, 1, 1, 8, 1, nil, make([]byte, 2000)), true},
		"a made-up depth":   {testDIB(40, 1, 1, 7, 0, nil, make([]byte, 2000)), true},
		"huge":              {testDIB(40, 1<<30, 1<<30, 32, 0, nil, make([]byte, 16)), false},
		"the lowest height": {testDIB(40, 1, -1<<31, 32, 0, nil, make([]byte, 16)), false},
		"no width":          {testDIB(40, 0, 1, 32, 0, nil, make([]byte, 16)), false},
		"a negative width":  {testDIB(40, -4, 1, 32, 0, nil, make([]byte, 16)), false},
	} {
		if _, err := DecodeDIB(tt.data); err == nil || errors.Is(err, ErrFormat) != tt.format {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func FuzzDecodeDIB(f *testing.F) {
	f.Add(testDIB(124, 2, 1, 32, 3, []uint32{0xff0000, 0xff00, 0xff, 0xff000000}, make([]byte, 8)))
	f.Add(testDIB(40, 2, 1, 8, 0, nil, make([]byte, 1028)))
	f.Fuzz(func(_ *testing.T, data []byte) {
		if d, err := parseDIB(data); err == nil && d.width*d.height < 1<<20 {
			d.image()
		}
	})
}
