package clipboard

import (
	"encoding/binary"
	"strings"
	"unicode/utf16"
)

// dropHeader is the size of the DROPFILES structure of Windows.
const dropHeader = 20

// parseDropFiles returns the paths in a CF_HDROP, which is a DROPFILES structure and then
// each path with a zero after it, up to an empty one.
func parseDropFiles(data []byte) []string {
	if len(data) < dropHeader {
		return nil
	}
	start, wide := binary.LittleEndian.Uint32(data), binary.LittleEndian.Uint32(data[16:]) != 0
	if start < dropHeader || uint64(start) > uint64(len(data)) {
		return nil
	}
	text := string(data[start:])
	if wide {
		units := make([]uint16, (len(data)-int(start))/2)
		for i := range units {
			units[i] = binary.LittleEndian.Uint16(data[int(start)+2*i:])
		}
		text = string(utf16.Decode(units))
	}
	var files []string
	for file := range strings.SplitSeq(text, "\x00") {
		if file == "" {
			break
		}
		files = append(files, file)
	}
	return files
}
