package mask

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strings"
	"testing"
)

// awkward needs an escape in every encoding.
const awkward = `zörp "q"/<&>'+\ 9x?~ÿ`

func TestTextMasksEncodings(t *testing.T) {
	t.Parallel()
	Add("AWKWARD", awkward)
	inJSON, err := json.Marshal(map[string]string{"a": awkward})
	if err != nil {
		t.Fatal(err)
	}
	twice, err := json.Marshal(string(inJSON))
	if err != nil {
		t.Fatal(err)
	}
	encoded := func(before string) string {
		return base64.StdEncoding.EncodeToString([]byte(before + awkward + "tail"))
	}
	for name, text := range map[string]string{
		"plain": awkward, "query": url.QueryEscape(awkward), "small percent": lowerPercent(url.QueryEscape(awkward)),
		"path": url.PathEscape(awkward), "JSON": string(inJSON), "JSON in JSON": string(twice), "HTML": html.EscapeString(awkward),
		"hex": fmt.Sprintf("%x", awkward), "HEX": fmt.Sprintf("%X", awkward), "Go": fmt.Sprintf("%q", awkward),
		"shell": strings.ReplaceAll(awkward, "'", `'\''`), "base64": encoded(""), "base64 after 1": encoded("a"), "base64 after 2": encoded("ab"),
		"base64 after a name": encoded("ada:"), "base64 for addresses": base64.URLEncoding.EncodeToString([]byte(awkward)),
	} {
		if got := Text("before " + text + " after"); !strings.Contains(got, "[secret:AWKWARD]") || !strings.HasPrefix(got, "before ") || !strings.HasSuffix(got, " after") {
			t.Errorf("%s: the value was not masked", name)
		}
	}
	if got := JSON(inJSON); !json.Valid(got) || !strings.Contains(string(got), "[secret:AWKWARD]") {
		t.Errorf("JSON() = %s", got)
	}
}

func TestTextMasksLinesOfALongValue(t *testing.T) {
	t.Parallel()
	Add("PEM", "-----BEGIN ZORP-----\nq9Xv3kLmPw7RtY2uBn5s\r\nshort\n-----END ZORP-----\n")
	if got := Text("  q9Xv3kLmPw7RtY2uBn5s\nshort"); got != "  [secret:PEM]\nshort" {
		t.Errorf("Text() = %q", got)
	}
}

func TestValuesThatOverlap(t *testing.T) {
	t.Parallel()
	Add("INNER", "overlap-zq1")
	Add("OUTER", "overlap-zq1-and-much-more-of-it")
	for text, want := range map[string]string{
		"overlap-zq1":                              "[secret:INNER]",
		"overlap-zq1-and-much-more-of-it":          "[secret:OUTER]",
		"overlap-zq1-and":                          "[secret:INNER]-and",
		"overlap-zq1-and-much-more":                "[secret:OUTER]",
		"overlap-overlap-zq1":                      "overlap-[secret:INNER]",
		"overlap-zq1overlap-zq1":                   "[secret:INNER][secret:INNER]",
		"overlap":                                  "overlap",
		"nothing of it, and an overlap-zq in text": "nothing of it, and an overlap-zq in text",
	} {
		if got := Text(text); got != want {
			t.Errorf("Text(%q) = %q, want %q", text, got, want)
		}
		for size := 1; size <= len(text); size++ {
			if got := inPieces(t, text, size); got != want {
				t.Errorf("%q in pieces of %d = %q, want %q", text, size, got, want)
			}
		}
	}
}

func inPieces(t *testing.T, text string, size int) string {
	t.Helper()
	var out bytes.Buffer
	w := NewWriter(&out)
	for len(text) > 0 {
		n := min(size, len(text))
		if _, err := w.Write([]byte(text[:n])); err != nil {
			t.Fatal(err)
		}
		text = text[n:]
	}
	if err := w.End(); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestWriterKeepsBackOnlyTheStartOfAValue(t *testing.T) {
	t.Parallel()
	Add("LATE", "#late-value-77")
	var out bytes.Buffer
	w := NewWriter(&out)
	for _, step := range []struct{ write, want string }{
		{"ready\n", "ready\n"}, {"a #la", "ready\na "}, {"mp\n", "ready\na #lamp\n"}, {"#late-va", "ready\na #lamp\n"},
	} {
		if _, err := w.Write([]byte(step.write)); err != nil || out.String() != step.want {
			t.Errorf("after %q: %q, %v, want %q", step.write, out.String(), err, step.want)
		}
	}
	if err := w.End(); err != nil || !strings.HasSuffix(out.String(), "\n[secret:LATE]") {
		t.Errorf("a program that ended inside a value: %q, %v", out.String(), err)
	}
}

func TestJSONStaysValidWithDigits(t *testing.T) {
	t.Parallel()
	Add("DIGITS", "90817263545")
	got := JSON(json.RawMessage(`{"n":190817263545,"list":[1,"90817263545"],"90817263545":true}`))
	if want := `{"[secret:DIGITS]":true,"list":[1,"[secret:DIGITS]"],"n":"1[secret:DIGITS]"}`; string(got) != want {
		t.Errorf("JSON() = %s, want %s", got, want)
	}
	if got := JSON(json.RawMessage(`{"n":1}`)); string(got) != `{"n":1}` {
		t.Errorf("JSON() changed other JSON: %s", got)
	}
}

func TestShortValuesAreLeft(t *testing.T) {
	t.Parallel()
	Add("SHORT", "zq-pin7")
	if got := Text("zq-pin7"); got != "zq-pin7" {
		t.Errorf("Text() = %q", got)
	}
}
