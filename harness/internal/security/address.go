package security

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"unicode/utf8"

	"golang.org/x/net/idna"
)

const maxAddressBytes = 4096

var (
	hostName    = regexp.MustCompile(`^[a-z0-9_-]+(\.[a-z0-9_-]+)*$`)
	numericHost = regexp.MustCompile(`(^|\.)(0x[0-9a-f]*|[0-9]+)$`)
)

// Address is a web address that a model may ask for: http or https, without a user
// name or password. Use [ParseAddress] to make one.
type Address struct {
	url  url.URL
	name string
}

// ParseAddress checks an address that did not come from the user and puts it in its
// plain form, so that what the user approves is what is opened.
func ParseAddress(raw string) (Address, error) {
	raw = strings.TrimSpace(raw)
	if len(raw) > maxAddressBytes {
		return Address{}, fmt.Errorf("the address is longer than %d bytes", maxAddressBytes)
	}
	u, err := url.Parse(raw)
	if err != nil {
		var parseErr *url.Error
		if errors.As(err, &parseErr) {
			err = parseErr.Err
		}
		return Address{}, fmt.Errorf("the address is not valid: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" || u.Hostname() == "" {
		return Address{}, errors.New("give a whole address that starts with http:// or https://, like https://example.com/page")
	}
	if u.User != nil {
		return Address{}, errors.New("an address with a user name or password is not allowed")
	}
	host, name, err := plainHost(u.Hostname())
	if err != nil {
		return Address{}, err
	}
	port, err := plainPort(u.Scheme, u.Port())
	if err != nil {
		return Address{}, err
	}
	u.Host = host + port
	u.RawQuery = escapeQuery(u.RawQuery)
	return Address{url: *u, name: name}, nil
}

// Resolve reads a reference that a page at a gives, such as the target of a redirect.
func (a Address) Resolve(ref string) (Address, error) {
	target, err := a.url.Parse(strings.TrimSpace(ref))
	if err != nil {
		return Address{}, errors.New("the address is not valid")
	}
	return ParseAddress(target.String())
}

// String returns the whole address. It has only printable ASCII characters.
func (a Address) String() string { return a.url.String() }

// Site returns scheme, host and port, which is what a user approves. The port is left
// out when it is the usual one of the scheme.
func (a Address) Site() string { return a.url.Scheme + "://" + a.url.Host }

// SpecialName returns the name of the site as its owner writes it, with the letters
// outside a-z escaped, such as "m\u00fcller.example". It is empty for a plain name.
// Such letters can make a name look like another one.
func (a Address) SpecialName() string { return a.name }

// plainHost returns host as it is sent to the network, and its special name if it has
// one.
func plainHost(host string) (plain, special string, err error) {
	invalid := fmt.Errorf("the site name %s is not valid", strconv.QuoteToASCII(host))
	plain = strings.ToLower(host)
	if strings.IndexFunc(host, func(r rune) bool { return r >= utf8.RuneSelf }) >= 0 {
		if plain, err = idna.Lookup.ToASCII(host); err != nil {
			return "", "", invalid
		}
	}
	plain = strings.TrimSuffix(plain, ".")
	if addr, err := netip.ParseAddr(plain); err == nil {
		addr = addr.Unmap().WithZone("")
		if addr.Is6() {
			return "[" + addr.String() + "]", "", CheckIP(addr)
		}
		return addr.String(), "", CheckIP(addr)
	}
	if numericHost.MatchString(plain) {
		return "", "", errors.New("write an IP address with four plain numbers, like 127.0.0.1")
	}
	if !hostName.MatchString(plain) {
		return "", "", invalid
	}
	if strings.HasPrefix(plain, "xn--") || strings.Contains(plain, ".xn--") {
		special = plain
		if name, err := idna.ToUnicode(plain); err == nil {
			quoted := strconv.QuoteToASCII(name)
			special = quoted[1 : len(quoted)-1]
		}
	}
	return plain, special, nil
}

func plainPort(scheme, port string) (string, error) {
	if port == "" {
		return "", nil
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", fmt.Errorf("%s is not a valid port", port)
	}
	if scheme == "http" && n == 80 || scheme == "https" && n == 443 {
		return "", nil
	}
	return ":" + strconv.FormatUint(n, 10), nil
}

// escapeQuery escapes what a browser would escape in a query, which package url leaves
// as it is.
func escapeQuery(query string) string {
	var b strings.Builder
	for i := range len(query) {
		c := query[i]
		if c <= ' ' || c >= 0x7f || strings.IndexByte("\"'<>\\^`{|}", c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// DenyLinkLocal is a [net.Dialer] Control function that refuses link-local addresses.
// It sees the address that is really connected to, after the name was looked up.
func DenyLinkLocal(_, address string, _ syscall.RawConn) error {
	target, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("unexpected network address %q", address)
	}
	return CheckIP(target.Addr())
}

// CheckIP returns an error for the address of a machine that a model may never reach.
func CheckIP(addr netip.Addr) error {
	if addr.Unmap().IsLinkLocalUnicast() {
		return errors.New("link-local addresses are not allowed, because cloud machines hand out keys there")
	}
	return nil
}
