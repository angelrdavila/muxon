package files

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTextOfAFile(t *testing.T) {
	t.Parallel()
	far := strings.Repeat("ab\n", sniffed/2)
	for _, tt := range []struct {
		name, content, text, shown, note string
	}{
		{"plain", "one\n\ttwo\n", "one\n\ttwo\n", "one\n\ttwo", ""},
		{"without a last line break", "one\ntwo", "one\ntwo", "one\ntwo", ""},
		{"empty lines at the end", "one\n\n\n", "one\n\n\n", "one\n\n", ""},
		{"line breaks of Windows", "one\r\ntwo\r\n", "one\r\ntwo\r\n", "one\ntwo", ""},
		{"line breaks of old systems", "one\rtwo\r", "one\rtwo\r", "one\ntwo", ""},
		{"empty", "", "", "", "empty"},
		{"only a byte order mark", "\uFEFF", "", "", "empty"},
		{"byte order mark", "\uFEFFzorp", "zorp", "zorp", ""},
		{"UTF-16 of Windows", "\xFF\xFEz\x00\xE9\x00\n\x00", "zé\n", "zé", "UTF-16"},
		{"UTF-16, other order", "\xFE\xFF\x00z\xD8\x3D\xDE\x00", "z😀", "z😀", "UTF-16"},
		{"UTF-16, cut off", "\xFF\xFEz\x00\xE9", "z\uFFFD", "z\uFFFD", "UTF-16"},
		{"another encoding", "caf\xE9 \xE8\xE8", "caf\uFFFD \uFFFD\uFFFD", "caf\uFFFD \uFFFD\uFFFD", "3 bytes are not UTF-8"},
		{"one wrong byte", "caf\xE9", "caf\uFFFD", "caf\uFFFD", "1 byte is not UTF-8"},
		{"a real replacement character", "\uFFFD", "\uFFFD", "\uFFFD", ""},
		{"characters nobody sees", "a\x1b[31m\u202eb\u2028c\u0085d", "a\x1b[31m\u202eb\u2028c\u0085d", "a<U+001B>[31m<U+202E>b<U+2028>c<U+0085>d", ""},
		{"characters without a width", "a\u200bb\u00adc\ufeffd\u3164e\U000E0041", "a\u200bb\u00adc\ufeffd\u3164e\U000E0041", "a<U+200B>b<U+00AD>c<U+FEFF>d<U+3164>e<U+E0041>", ""},
		{"only a line break", "\n", "\n", "", "only one empty line"},
		{"only a line break of Windows", "\r\n", "\r\n", "", "only one empty line"},
		{"emoji with a variation selector", "❤\ufe0f", "❤\ufe0f", "❤\ufe0f", ""},
		{"joined emoji", "👩\u200d💻", "👩\u200d💻", "👩\u200d💻", ""},
		{"zero far from the start", far + "\x00", far + "\x00", far + "<U+0000>", ""},
	} {
		file, err := parse([]byte(tt.content))
		if err != nil || file.Text != tt.text || file.Shown != tt.shown {
			t.Errorf("%s: %+v, %v", tt.name, file, err)
		}
		notes := strings.Join(file.Notes, "\n")
		if !strings.Contains(notes, tt.note) || (notes == "") != (tt.note == "") {
			t.Errorf("%s: the notes are %q, want %q", tt.name, notes, tt.note)
		}
	}
	for name, content := range map[string]string{"zero": "PNG\x00", "UTF-32": "\xFF\xFE\x00\x00z\x00\x00\x00", "UTF-16 without a mark": "z\x00o\x00"} {
		if _, err := parse([]byte(content)); !errors.Is(err, ErrBinary) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTextThatDoesNotFit(t *testing.T) {
	t.Parallel()
	many := strings.Repeat("zorp\n", maxLines+5)
	long := strings.Repeat("é", maxLine)
	wide := strings.Repeat(strings.Repeat("x", maxLine)+"\n", maxLines)
	for _, tt := range []struct {
		name, text string
		lines      int
		notes      []string
	}{
		{"as many lines as fit", strings.Repeat("zorp\n", maxLines), maxLines, nil},
		{"many lines", many, maxLines, []string{"Only the first 10000 of 10005 lines are shown"}},
		{"a line that just fits", long + "\n" + long, 2, nil},
		{"a long line", long + "abc", 1, []string{"1 line is longer than 2000 characters. The other 3 are not"}},
		{"long lines", long + "abc\nshort\n" + long + "ab", 3, []string{"2 lines are longer than 2000 characters. The other 5 are not"}},
		{"many wide lines", wide, maxShown/(maxLine+1) + 1, []string{"of 10000 lines are shown"}},
	} {
		file, err := parse([]byte(tt.text))
		if err != nil || file.Text != tt.text {
			t.Fatalf("%s: the text is not whole: %v", tt.name, err)
		}
		if lines := strings.Count(file.Shown, "\n") + 1; lines != tt.lines || len(file.Shown) > maxShown+4*maxLine {
			t.Errorf("%s: shows %d lines in %d bytes, want %d lines", tt.name, lines, len(file.Shown), tt.lines)
		}
		if len(file.Notes) != len(tt.notes) {
			t.Fatalf("%s: the notes are %q, want %q", tt.name, file.Notes, tt.notes)
		}
		for i, want := range tt.notes {
			if !strings.Contains(file.Notes[i], want) {
				t.Errorf("%s: the note is %q, want %q", tt.name, file.Notes[i], want)
			}
		}
	}
	if file, _ := parse([]byte(long + "abc")); file.Shown != long+"…" {
		t.Errorf("the end of a long line: %q", file.Shown[len(long)-2:])
	}
}

func TestSizeOfAFile(t *testing.T) {
	t.Parallel()
	p, root := project(t, map[string]string{"most": "", "more": ""})
	for name, size := range map[string]int64{"most": maxSize, "more": maxSize + 1} {
		if err := os.Truncate(filepath.Join(root, name), size); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := p.File("most"); !errors.Is(err, ErrBinary) {
		t.Errorf("a file of the largest size that is read: %v", err)
	}
	if _, err := p.File("more"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("a larger file: %v", err)
	}
}

func TestReason(t *testing.T) {
	t.Parallel()
	seen := map[string]error{}
	for _, err := range []error{ErrBinary, ErrTooLarge, ErrSpecial, ErrOutside, ErrBroken, ErrLoop, fs.ErrNotExist, fs.ErrPermission, errors.New("zorp")} {
		reason := Reason(&fs.PathError{Op: "open", Path: "x", Err: err})
		if reason == "" || seen[reason] != nil {
			t.Errorf("%v and %v have the reason %q", err, seen[reason], reason)
		}
		seen[reason] = err
	}
	if reason := Reason(errors.New("zorp")); !strings.Contains(reason, "zorp") {
		t.Errorf("an unknown reason: %q", reason)
	}
}
