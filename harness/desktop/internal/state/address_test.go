package state

import (
	"net/url"
	"slices"
	"strings"
	"testing"
)

func TestParseAddress(t *testing.T) {
	for typed, want := range map[string]string{
		"localhost:3000":                      "http://localhost:3000/",
		"  localhost:3000/a/b?c=d#e\n":        "http://localhost:3000/a/b?c=d#e",
		"localhost":                           "http://localhost/",
		"zorp":                                "http://zorp/",
		"zorp.localhost":                      "http://zorp.localhost/",
		"my_app.test/x":                       "http://my_app.test/x",
		"127.0.0.1:8080?x":                    "http://127.0.0.1:8080/?x",
		"[::1]:3000/":                         "http://[::1]:3000/",
		"::1":                                 "http://[::1]/",
		"fe80::1":                             "http://[fe80::1]/",
		"[0:0:0:0:0:0:0:1]:3000":              "http://[::1]:3000/",
		"[::FFFF:127.0.0.1]:3000":             "http://127.0.0.1:3000/",
		"example.com":                         "https://example.com/",
		"EXAMPLE.com/Path?Q=A":                "https://example.com/Path?Q=A",
		"example.com.":                        "https://example.com./",
		"example.com:8000":                    "http://example.com:8000/",
		"example.com:443":                     "https://example.com/",
		"//example.com/a":                     "https://example.com/a",
		"HTTP://LOCALHOST:03000/Ab":           "http://localhost:3000/Ab",
		"http:localhost:3000":                 "http://localhost:3000/",
		"http://localhost:80":                 "http://localhost/",
		"https://localhost:443/#/login":       "https://localhost/#/login",
		"https://localhost:80":                "https://localhost:80/",
		"Bücher.example/ü x":                  "https://xn--bcher-kva.example/%C3%BC%20x",
		"例え.テスト":                              "https://xn--r8jz45g.xn--zckzah/",
		"localhost:3000/a%20b/100%?q=[1]&r=%": "http://localhost:3000/a%20b/100%25?q=%5B1%5D&r=%25",
		"localhost:3000/#a#b":                 "http://localhost:3000/#a%23b",
		"localhost:3000?next=http://a.b/@c":   "http://localhost:3000/?next=http://a.b/@c",
		"localhost:3000/@user":                "http://localhost:3000/@user",
	} {
		got, err := ParseAddress(typed)
		if err != nil || got.String() != want {
			t.Errorf("ParseAddress(%q) = %q, %v, want %q", typed, got, err, want)
			continue
		}
		if again, err := ParseAddress(got.String()); err != nil || again.String() != want {
			t.Errorf("ParseAddress(%q) = %q, %v, want no change", got, again, err)
		}
		if u, err := url.Parse(want); err != nil || u.Host == "" {
			t.Errorf("%q is not a web address: %v", want, err)
		}
	}
}

func TestRefuseAnAddress(t *testing.T) {
	for typed, reason := range map[string]string{
		"":                             "enter an address",
		"   ":                          "enter an address",
		"how to center a div?":         "does not search",
		"hello world":                  "does not search",
		"file:///etc/passwd":           "not file addresses",
		"/etc/passwd":                  "name of the site is missing",
		":3000":                        "name of the site is missing",
		"http://":                      "name of the site is missing",
		"javascript:alert(1)":          "not javascript addresses",
		"JavaScript:alert(1)":          "not javascript addresses",
		"data:text/html,x":             "not data addresses",
		"about:blank":                  "not about addresses",
		"mailto:a@example.com":         "not mailto addresses",
		"zorp-9://x":                   "not zorp-9 addresses",
		`C:\Users\x\index.html`:        "not c addresses",
		"http://user:secret@localhost": "user name",
		"user@localhost:3000":          "user name",
		"localhost:0":                  "a port is",
		"localhost:99999":              "a port is",
		"localhost:30a":                "a port is",
		"localhost:6000":               "browsers refuse port 6000",
		"3000":                         "in full",
		"127.1":                        "in full",
		"0x7f.1":                       "in full",
		"[fe80::1%25en0]:3000":         "zone",
		"fe80::1%en0":                  "zone",
		"a..b":                         "name of a site",
		"~/index.html":                 "name of a site",
		"local\thost:3000":             "does not search",
		"local\x00host:3000":           "name of a site",
		"a%62c.example":                "name of a site",
		`localhost\@example.com`:       "user name",
	} {
		got, err := ParseAddress(typed)
		if err == nil || !strings.Contains(err.Error(), reason) || got != (Address{}) {
			t.Errorf("ParseAddress(%q) = %q, %v, want an error with %q", typed, got, err, reason)
		}
		if err != nil && strings.Contains(err.Error(), "secret") {
			t.Errorf("the reason repeats a secret: %v", err)
		}
	}
}

func TestSchemeOfAnAddress(t *testing.T) {
	for typed, want := range map[string]struct {
		scheme  string
		guessed bool
	}{
		"example.com": {"https", true}, "http://example.com": {"http", false}, "localhost:3000": {"http", true}, "https://localhost:3000": {"https", false},
	} {
		address, err := ParseAddress(typed)
		if scheme, guessed := address.Scheme(); err != nil || scheme != want.scheme || guessed != want.guessed {
			t.Errorf("%q has the scheme %q, guessed: %v, %v", typed, scheme, guessed, err)
		}
	}
}

func parse(t *testing.T, typed string) Address {
	t.Helper()
	address, err := ParseAddress(typed)
	if err != nil {
		t.Fatal(err)
	}
	return address
}

func TestOriginsOfAnAddress(t *testing.T) {
	for typed, want := range map[string][]string{
		"localhost:3000/a?b":       {"http://localhost:3000"},
		"https://zorp.test":        {"https://zorp.test"},
		"[::1]/x":                  {"http://[::1]"},
		"192.168.1.2":              {"http://192.168.1.2"},
		"https://example.com:8443": {"https://example.com:8443"},
		"example.com":              {"http://example.com", "https://example.com", "http://www.example.com", "https://www.example.com"},
		"http://www.example.com/":  {"http://www.example.com", "https://www.example.com", "http://example.com", "https://example.com"},
	} {
		if got := parse(t, typed).Origins(); !slices.Equal(got, want) {
			t.Errorf("the page at %q may lead to %q, want %q", typed, got, want)
		}
	}
}
