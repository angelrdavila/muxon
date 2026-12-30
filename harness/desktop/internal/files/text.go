package files

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// What fits on the screen. The window measures every line once, so more would make it
// wait.
const (
	maxLines = 10000
	// maxLine counts characters, and maxShown bytes.
	maxLine  = 2000
	maxShown = 1 << 20
	// sniffed is how much of a file git looks at to decide whether it is text.
	sniffed = 8000
)

// File is the text of a file.
type File struct {
	// Text is the whole text in UTF-8, without a byte order mark.
	Text string
	// Shown is what the window draws: the lines that fit, separated by "\n", with
	// characters that nobody could see written as their number.
	Shown string
	// Notes say how Shown differs from the file, for the user.
	Notes []string
}

// File reads a file. The error is one of this package or of [fs], see [Reason].
func (p Project) File(name string) (File, error) {
	file, info, err := p.open(name)
	if err != nil {
		return File{}, err
	}
	defer file.Close()
	if info.IsDir() {
		return File{}, ErrFolder
	}
	if info.Size() > maxSize {
		return File{}, ErrTooLarge
	}
	content, err := io.ReadAll(io.LimitReader(file, maxSize+1))
	if err != nil {
		return File{}, err
	}
	if len(content) > maxSize {
		return File{}, ErrTooLarge
	}
	return parse(content)
}

// Reason tells the user why a file is not shown.
func Reason(err error) string {
	switch {
	case errors.Is(err, ErrBinary):
		return "This file is not text."
	case errors.Is(err, ErrTooLarge):
		return fmt.Sprintf("This file is larger than %d MB, which is too large to show here.", maxSize>>20)
	case errors.Is(err, ErrSpecial):
		return "This is not a normal file but something like a device or a pipe, so muxon does not read it."
	case errors.Is(err, ErrOutside):
		return "This link leads out of the project, so muxon does not follow it."
	case errors.Is(err, ErrBroken):
		return "This link leads to nothing."
	case errors.Is(err, ErrLoop):
		return "This link leads back to a folder that it is in."
	case errors.Is(err, fs.ErrNotExist):
		return "This file is gone."
	case errors.Is(err, fs.ErrPermission):
		return "The system does not let muxon read this file."
	default:
		return "This file could not be read: " + err.Error()
	}
}

func parse(content []byte) (File, error) {
	text, notes := decode(content)
	if strings.IndexByte(text[:min(len(text), sniffed)], 0) >= 0 {
		return File{}, ErrBinary
	}
	if text == "" {
		return File{Notes: append(notes, "This file is empty.")}, nil
	}
	shown, cuts := fit(text)
	return File{Text: text, Shown: shown, Notes: append(notes, cuts...)}, nil
}

// decode returns the text of a file, and what the user should know about its encoding.
func decode(content []byte) (string, []string) {
	if content, ok := bytes.CutPrefix(content, []byte{0xFF, 0xFE}); ok {
		return decodeWide(content, binary.LittleEndian)
	}
	if content, ok := bytes.CutPrefix(content, []byte{0xFE, 0xFF}); ok {
		return decodeWide(content, binary.BigEndian)
	}
	content = bytes.TrimPrefix(content, []byte("\uFEFF"))
	if utf8.Valid(content) {
		return string(content), nil
	}
	wrong := 0
	for rest := content; len(rest) > 0; {
		char, size := utf8.DecodeRune(rest)
		if char == utf8.RuneError && size == 1 {
			wrong++
		}
		rest = rest[size:]
	}
	note := fmt.Sprintf("%s not UTF-8 and shown as \uFFFD. The file may have another encoding.", count(wrong, "byte is", "bytes are"))
	return string(bytes.Runes(content)), []string{note}
}

func decodeWide(content []byte, order binary.ByteOrder) (string, []string) {
	units := make([]uint16, 0, len(content)/2+1)
	for ; len(content) > 1; content = content[2:] {
		units = append(units, order.Uint16(content))
	}
	if len(content) == 1 {
		units = append(units, utf8.RuneError)
	}
	return string(utf16.Decode(units)), []string{"This file is in UTF-16."}
}

// fit returns the lines that the window draws, and what it leaves out.
func fit(text string) (string, []string) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	text = strings.TrimSuffix(text, "\n")
	var shown strings.Builder
	lines, long, left := 0, 0, 0
	for line := range strings.SplitSeq(text, "\n") {
		if lines == maxLines || shown.Len() > maxShown {
			break
		}
		if lines > 0 {
			shown.WriteByte('\n')
		}
		lines++
		if more := drawLine(&shown, line); more > 0 {
			long++
			left += more
		}
	}
	var notes []string
	if shown.Len() == 0 {
		notes = append(notes, "This file has only one empty line.")
	}
	if total := strings.Count(text, "\n") + 1; total > lines {
		notes = append(notes, fmt.Sprintf("Only the first %d of %d lines are shown. Copy takes all of them.", lines, total))
	}
	if long > 0 {
		notes = append(notes, fmt.Sprintf("%s longer than %d characters. The other %d are not shown, but Copy takes them.", count(long, "line is", "lines are"), maxLine, left))
	}
	return shown.String(), notes
}

// drawLine writes the start of a line and returns how many characters it left out.
func drawLine(shown *strings.Builder, line string) int {
	drawn := 0
	for i, char := range line {
		if drawn == maxLine {
			shown.WriteString("…")
			return utf8.RuneCountInString(line[i:])
		}
		drawn++
		if unseen(char) {
			fmt.Fprintf(shown, "<U+%04X>", char)
			continue
		}
		shown.WriteRune(char)
	}
	return 0
}

// unseen reports whether a character is invisible or changes the text around it. Joiners
// and variation selectors are not, because they are a part of the character before them,
// as in many emoji.
func unseen(char rune) bool {
	if char == '\t' || unicode.In(char, unicode.Join_Control, unicode.Prepended_Concatenation_Mark) {
		return false
	}
	return unicode.In(char, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp, unicode.Other_Default_Ignorable_Code_Point)
}

func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
