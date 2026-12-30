package security

import (
	"strings"
	"testing"
)

func TestParseAddress(t *testing.T) {
	tests := []struct{ raw, want, site, special string }{
		{"https://example.com", "https://example.com", "https://example.com", ""},
		{" HTTPS://Example.COM:443/A?b=c#d ", "https://example.com/A?b=c#d", "https://example.com", ""},
		{"http://example.com:0080/", "http://example.com/", "http://example.com", ""},
		{"http://example.com:443/", "http://example.com:443/", "http://example.com:443", ""},
		{"http://example.com./x", "http://example.com/x", "http://example.com", ""},
		{"http://localhost:3000/a b", "http://localhost:3000/a%20b", "http://localhost:3000", ""},
		{"http://my_app.localhost:3000", "http://my_app.localhost:3000", "http://my_app.localhost:3000", ""},
		{"http://[::1]:8080/", "http://[::1]:8080/", "http://[::1]:8080", ""},
		{"http://[::ffff:127.0.0.1]/", "http://127.0.0.1/", "http://127.0.0.1", ""},
		{"https://example.com/?q=\"<\u202e> \u0430", "https://example.com/?q=%22%3C%E2%80%AE%3E%20%D0%B0", "https://example.com", ""},
		{"https://example.com/p\u0430th#\u202e", "https://example.com/p%D0%B0th#%E2%80%AE", "https://example.com", ""},
		{"https://p\u0430ypal.example/", "https://xn--pypal-4ve.example/", "https://xn--pypal-4ve.example", `p\u0430ypal.example`},
		{"https://xn--pypal-4ve.example/", "https://xn--pypal-4ve.example/", "https://xn--pypal-4ve.example", `p\u0430ypal.example`},
		{"https://m\u00fcller.example", "https://xn--mller-kva.example", "https://xn--mller-kva.example", `m\u00fcller.example`},
		{"https://\uff45\uff58ample.com\u3002org", "https://example.com.org", "https://example.com.org", ""},
	}
	for _, tt := range tests {
		got, err := ParseAddress(tt.raw)
		if err != nil {
			t.Errorf("ParseAddress(%q): %v", tt.raw, err)
			continue
		}
		if got.String() != tt.want || got.Site() != tt.site || got.SpecialName() != tt.special {
			t.Errorf("ParseAddress(%q) = %q, site %q, special %q; want %q, %q, %q", tt.raw, got, got.Site(), got.SpecialName(), tt.want, tt.site, tt.special)
		}
		if again, err := ParseAddress(got.String()); err != nil || again.String() != got.String() {
			t.Errorf("ParseAddress(%q) again = %q, %v", got, again, err)
		}
	}
}

func TestParseAddressRefuses(t *testing.T) {
	for raw, want := range map[string]string{
		"":                                      "whole address",
		"example.com/docs":                      "whole address",
		"localhost:3000":                        "whole address",
		"/etc/passwd":                           "whole address",
		"file:///etc/passwd":                    "whole address",
		"ftp://example.com":                     "whole address",
		"zorp://example.com":                    "whole address",
		"javascript:alert(1)":                   "whole address",
		"http:example.com":                      "whole address",
		"http://":                               "whole address",
		"https://user:pw@example.com":           "user name or password",
		"https://example.com@evil.example/":     "user name or password",
		"https://example.com\\@evil.example":    "not valid",
		"https://example.com:99999":             "valid port",
		"https://example.com:x":                 "not valid",
		"https://exa mple.com":                  "not valid",
		"https://exam\u202eple.com":             "not valid",
		"https://a..b/":                         "not valid",
		"https://a\n.example":                   "not valid",
		"http://169.254.169.254/latest":         "link-local",
		"http://169.254.1.1:8080":               "link-local",
		"http://[fe80::1]/":                     "link-local",
		"http://[fe80::1%25en0]/":               "link-local",
		"http://[::ffff:169.254.169.254]/":      "link-local",
		"http://\uff11\uff16\uff19.254.169.254": "link-local",
		"http://2852039166/":                    "IP address",
		"http://0xa9fea9fe/":                    "IP address",
		"http://0251.0376.0251.0376/":           "IP address",
		"http://127.1/":                         "IP address",
		"https://example.com/" + strings.Repeat("a", maxAddressBytes): "longer than",
	} {
		if got, err := ParseAddress(raw); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ParseAddress(%.60q) = %q, %v; want an error with %q", raw, got, err, want)
		}
	}
}

func TestResolveAddress(t *testing.T) {
	from, err := ParseAddress("https://example.com/a/b?c=d")
	if err != nil {
		t.Fatal(err)
	}
	for ref, want := range map[string]string{
		"../x":                    "https://example.com/x",
		"?e":                      "https://example.com/a/b?e",
		"//other.example/y":       "https://other.example/y",
		"http://example.com/a":    "http://example.com/a",
		"http://169.254.169.254/": "",
		"file:///etc/passwd":      "",
		"http://a:b@c.example/":   "",
		"http://%zz":              "",
	} {
		got, err := from.Resolve(ref)
		if want == "" {
			if err == nil {
				t.Errorf("Resolve(%q) = %q, want an error", ref, got)
			}
			continue
		}
		if err != nil || got.String() != want {
			t.Errorf("Resolve(%q) = %q, %v; want %q", ref, got, err, want)
		}
	}
}

func TestDenyLinkLocal(t *testing.T) {
	for address, denied := range map[string]bool{
		"169.254.169.254:80":      true,
		"[fe80::1%en0]:443":       true,
		"[::ffff:169.254.0.1]:80": true,
		"not an address":          true,
		"127.0.0.1:80":            false,
		"[::1]:80":                false,
		"192.168.1.1:80":          false,
		"[2001:db8::1]:443":       false,
	} {
		if err := DenyLinkLocal("tcp", address, nil); (err != nil) != denied {
			t.Errorf("DenyLinkLocal(%q) = %v, want denied %t", address, err, denied)
		}
	}
}
