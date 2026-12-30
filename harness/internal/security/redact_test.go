package security

import "testing"

func TestRedactAPIKey(t *testing.T) {
	in := "DEEPINFRA_API_KEY=sk-abcdefghijklmnop"
	out := RedactSecrets(in)
	if out == in || stringsContains(out, "sk-abcdefghij") {
		t.Fatalf("got %q", out)
	}
}

func TestOnlySites(t *testing.T) {
	for in, want := range map[string]string{
		"": "", "no address, but https:// and a/b": "no address, but https:// and a/b",
		"could not read http://127.0.0.1:4000/ZORP/: no answer":           "could not read http://127.0.0.1:4000: no answer",
		`source="http://[::1]:4000/ZORP/a%20b?key=zorp#c" trust="none"`:   `source="http://[::1]:4000" trust="none"`,
		"HTTPS://a.example/x redirects to https://b.example?zorp.":        "HTTPS://a.example redirects to https://b.example.",
		"see <https://zorp:secret@a.example/x>, (https://a.example)":      "see <https://a.example>, (https://a.example)",
		"https://a.example/it's/ZORP and\nhttps://b.example#ZORP the end": "https://a.example and\nhttps://b.example the end",
	} {
		if got := OnlySites(in); got != want {
			t.Errorf("OnlySites(%q) = %q, want %q", in, got, want)
		}
	}
}

func stringsContains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && indexOf(s, sub) >= 0)
}

func indexOf(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}
