package state

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"golang.org/x/net/idna"
)

// Address is a complete web address, written as browsers write it.
type Address struct {
	text    string
	guessed bool
}

// ParseAddress reads what the user typed in an address field. The error is for the user,
// and does not repeat the address, which may hold a secret.
func ParseAddress(typed string) (Address, error) {
	typed = strings.TrimSpace(typed)
	scheme, rest := splitScheme(typed)
	switch {
	case typed == "":
		return Address{}, errors.New("enter an address, such as localhost:3000")
	case scheme != "" && scheme != "http" && scheme != "https":
		return Address{}, fmt.Errorf("muxon opens only http and https addresses here, not %s addresses", scheme)
	}
	site, page := rest, ""
	if end := strings.IndexAny(rest, "/?#"); end >= 0 {
		site, page = rest[:end], rest[end:]
	}
	switch {
	case strings.ContainsFunc(site, unicode.IsSpace):
		return Address{}, errors.New("this is not an address, and muxon does not search the web")
	case strings.Contains(site, "@"):
		return Address{}, errors.New("muxon does not open an address with a user name or a password in it")
	}
	name, port := splitPort(site)
	host, err := hostName(name)
	if err != nil {
		return Address{}, err
	}
	guessed := scheme == ""
	if guessed {
		scheme = likelyScheme(host, port)
	}
	if port != "" {
		number, err := strconv.ParseUint(port, 10, 16)
		switch {
		case err != nil || number == 0:
			return Address{}, errors.New("a port is a number from 1 to 65535")
		case slices.Contains(blockedPorts, uint16(number)):
			return Address{}, fmt.Errorf("browsers refuse port %d, because it belongs to another kind of service. Let the server use another port", number)
		case scheme == "http" && number != 80 || scheme == "https" && number != 443:
			host = fmt.Sprintf("%s:%d", host, number)
		}
	}
	if !strings.HasPrefix(page, "/") {
		page = "/" + page
	}
	text := scheme + "://" + host + escapePage(page)
	if _, err := url.Parse(text); err != nil {
		return Address{}, errors.New("this is not a web address")
	}
	return Address{text: text, guessed: guessed}, nil
}

// String returns the address. Do not log it: its query may hold a secret.
func (a Address) String() string { return a.text }

// Scheme returns "http" or "https", and whether muxon chose it because the user named none.
func (a Address) Scheme() (scheme string, guessed bool) {
	scheme, _, _ = strings.Cut(a.text, "://")
	return scheme, a.guessed
}

// site returns the scheme, the host and the port.
func (a Address) site() string {
	scheme, rest, _ := strings.Cut(a.text, "://")
	host, _, _ := strings.Cut(rest, "/")
	return scheme + "://" + host
}

// Origins returns the sites that the page at a may lead to: its own site, and the same
// name with https and with or without "www.", where many sites send their visitors.
func (a Address) Origins() []string {
	u, err := url.Parse(a.text)
	if err != nil {
		return nil
	}
	if u.Port() != "" || isLocal(u.Hostname()) {
		return []string{u.Scheme + "://" + u.Host}
	}
	other, found := strings.CutPrefix(u.Host, "www.")
	if !found {
		other = "www." + u.Host
	}
	return []string{"http://" + u.Host, "https://" + u.Host, "http://" + other, "https://" + other}
}

// schemePart is a scheme that does not look like a host with a port.
var schemePart = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*):([^0-9].*|)$`)

// splitScheme returns the scheme in lower case, or "" if there is none, and what follows
// it and its slashes.
func splitScheme(typed string) (scheme, rest string) {
	parts := schemePart.FindStringSubmatch(typed)
	if _, err := netip.ParseAddr(typed); err == nil || parts == nil {
		return "", strings.TrimPrefix(typed, "//")
	}
	return strings.ToLower(parts[1]), strings.TrimLeft(parts[2], "/")
}

// splitPort returns the name of a site without the brackets of an IPv6 address, and its
// port, or "".
func splitPort(site string) (name, port string) {
	if _, err := netip.ParseAddr(site); err == nil {
		return site, ""
	}
	name = site
	if colon := strings.LastIndexByte(site, ':'); colon > strings.LastIndexByte(site, ']') {
		name, port = site[:colon], site[colon+1:]
	}
	return strings.TrimSuffix(strings.TrimPrefix(name, "["), "]"), port
}

// siteNames turns the name of a site into the ASCII form that browsers use.
var siteNames = idna.New(idna.MapForLookup(), idna.Transitional(false), idna.StrictDomainName(false), idna.CheckHyphens(false))

var (
	plainName = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)*\.?$`)
	// numberLabel is an ending that makes browsers read a name as an IPv4 address.
	numberLabel = regexp.MustCompile(`^([0-9]+|0x[0-9a-f]*)$`)
)

// hostName writes a host as browsers do. A page whose host is written in another way is
// taken for another site, and its load is refused without an error.
func hostName(name string) (string, error) {
	if ip, err := netip.ParseAddr(name); err == nil {
		switch ip = ip.Unmap(); {
		case ip.Zone() != "":
			return "", errors.New("browsers do not open an address with a network zone")
		case ip.Is6():
			return "[" + ip.String() + "]", nil
		}
		return ip.String(), nil
	}
	if name == "" {
		return "", errors.New("the name of the site is missing. Enter an address such as localhost:3000")
	}
	host, err := siteNames.ToASCII(name)
	if err != nil || !plainName.MatchString(host) {
		return "", errors.New("this is not the name of a site")
	}
	if numberLabel.MatchString(lastLabel(host)) {
		return "", errors.New("write an IP address in full, such as 127.0.0.1")
	}
	return host, nil
}

func lastLabel(host string) string {
	host = strings.TrimSuffix(host, ".")
	return host[strings.LastIndexByte(host, '.')+1:]
}

// localNames are the endings that are reserved for private use, so that no public
// authority gives them a certificate (RFC 6761, RFC 6762 and ICANN's "internal").
var localNames = []string{"localhost", "local", "test", "internal"}

// isLocal reports whether host is an IP address or a name of a private network.
func isLocal(host string) bool {
	_, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil || !strings.Contains(strings.TrimSuffix(host, "."), ".") || slices.Contains(localNames, lastLabel(host))
}

// likelyScheme guesses the scheme of an address without one. The user can always write it.
func likelyScheme(host, port string) string {
	if port == "443" || port == "" && !isLocal(host) {
		return "https"
	}
	return "http"
}

// escapePage escapes what may not stand in the path, the query and the fragment of an
// address, and leaves what is escaped already.
func escapePage(page string) string {
	var out strings.Builder
	inFragment := false
	for i := range len(page) {
		c := page[i]
		allowed := c > ' ' && c < 0x7f && !strings.ContainsRune("\"<>[\\]^`{|}", rune(c))
		switch c {
		case '%':
			_, err := strconv.ParseUint(page[i+1:min(i+3, len(page))], 16, 8)
			allowed = err == nil && i+3 <= len(page)
		case '#':
			allowed, inFragment = !inFragment, true
		}
		if allowed {
			out.WriteByte(c)
		} else {
			fmt.Fprintf(&out, "%%%02X", c)
		}
	}
	return out.String()
}

// blockedPorts are the bad ports of the Fetch standard. Browsers do not connect to them,
// and the system's web view does not even report an error.
// See https://fetch.spec.whatwg.org/#port-blocking.
var blockedPorts = []uint16{
	1, 7, 9, 11, 13, 15, 17, 19, 20, 21, 22, 23, 25, 37, 42, 43, 53, 69, 77, 79, 87, 95, 101, 102, 103, 104, 109, 110, 111,
	113, 115, 117, 119, 123, 135, 137, 139, 143, 161, 179, 389, 427, 465, 512, 513, 514, 515, 526, 530, 531, 532, 540, 548, 554,
	556, 563, 587, 601, 636, 989, 990, 993, 995, 1719, 1720, 1723, 2049, 3659, 4045, 4190, 5060, 5061, 6000, 6566, 6665, 6666,
	6667, 6668, 6669, 6679, 6697, 10080,
}
