package mask

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"strconv"
	"strings"
)

// shortestLine is the fewest bytes of a line that is masked on its own. Values with several
// lines, such as private keys, are often printed line by line.
const shortestLine = 16

// forms returns value and how common encodings write it, each once.
func forms(value string) []string {
	plain := []string{value}
	if lines := strings.Split(value, "\n"); len(lines) > 1 {
		for _, line := range lines {
			if line = strings.TrimSpace(line); len(line) >= shortestLine {
				plain = append(plain, line)
			}
		}
	}
	var all []string
	seen := map[string]bool{}
	for _, p := range plain {
		for _, form := range encodings(p) {
			if len(form) >= Shortest && !seen[form] {
				seen[form] = true
				all = append(all, form)
			}
		}
	}
	return all
}

func encodings(value string) []string {
	query := url.QueryEscape(value)
	percent := strings.ReplaceAll(query, "+", "%20")
	all := []string{
		value, query, percent, url.PathEscape(value),
		lowerPercent(query), lowerPercent(percent), lowerPercent(url.PathEscape(value)),
		strings.NewReplacer("%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(percent),
		hex.EncodeToString([]byte(value)), fmt.Sprintf("%X", value),
		html.EscapeString(value), strings.ReplaceAll(value, "'", `'\''`),
		unquoted(strconv.Quote(value)), unquoted(strconv.QuoteToASCII(value)),
	}
	once := jsonForms(value)
	all = append(all, once...)
	for _, form := range once {
		all = append(all, jsonForms(form)...)
	}
	return append(all, base64Forms(value)...)
}

// lowerPercent writes percent-encoding with small letters.
func lowerPercent(text string) string {
	out := []byte(text)
	for i := 0; i+2 < len(out); i++ {
		if out[i] == '%' {
			copy(out[i+1:], strings.ToLower(string(out[i+1:i+3])))
			i += 2
		}
	}
	return string(out)
}

// jsonForms returns what is between the quotes when value is a JSON string, with and without
// the escapes that are only meant for HTML.
func jsonForms(value string) []string {
	escaped, err := json.Marshal(value)
	if err != nil {
		return nil
	}
	var plain strings.Builder
	encoder := json.NewEncoder(&plain)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return nil
	}
	return []string{
		unquoted(string(escaped)), unquoted(strings.TrimSpace(plain.String())),
		strings.ReplaceAll(unquoted(strings.TrimSpace(plain.String())), "/", `\/`),
	}
}

func unquoted(quoted string) string { return quoted[1 : len(quoted)-1] }

// base64Forms returns the characters of base64 that only depend on value, for each of the three
// places that it can have in what is encoded, such as after a user name and a colon.
func base64Forms(value string) []string {
	var all []string
	for before := range 3 {
		data := append(make([]byte, before), value...)
		first, end := (before*8+5)/6, len(data)*8/6
		for _, encoding := range []*base64.Encoding{base64.RawStdEncoding, base64.RawURLEncoding} {
			all = append(all, encoding.EncodeToString(data)[first:end])
		}
	}
	return all
}
