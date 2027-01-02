// Package secret keeps what the user lets the model use without seeing it, such as passwords
// and tokens. A file in the muxon home has their names and rules, and only the keyring of the
// system has the values.
package secret

import (
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/zalando/go-keyring"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

// service is the name of the secrets in the keyring. It is not that of the provider keys, so
// that no entry in the file can lead to one of those.
const service = "muxon secrets"

// maxDescription is the most characters of a description, because each request to a model has
// those of all secrets.
const maxDescription = 120

// Secret is what muxon knows about a secret without its value.
type Secret struct {
	// Name is also the environment variable in which a command gets the value.
	Name string `json:"name"`
	// Description tells the model what the secret is for.
	Description string `json:"description,omitempty"`
	// Commands says that commands can get the value, each after the user allowed it.
	Commands bool `json:"commands"`
	// Sites are the websites in whose fields the value can be typed, each after the user allowed
	// it, such as "https://example.com". Another name below the same domain is another site.
	Sites []string `json:"sites,omitempty"`
	// Entry is where the value is in the keyring. Each value has its own, so that a failure
	// leaves either the old one or the new one, and two muxon homes don't share any.
	Entry string `json:"entry"`
}

// UsableOn reports whether the value can be typed on the site of address.
func (s Secret) UsableOn(address security.Address) bool {
	return slices.Contains(s.Sites, address.Site())
}

// Value is the value of a secret. It hides itself from logs, errors and everything else that
// formats it. It is in a function, because fmt prints the fields of a struct that holds a Value
// in a private field.
type Value struct{ reveal func() string }

// Reveal returns the value for the program or page that needs it.
func (v Value) Reveal() string { return v.reveal() }

func (Value) String() string { return "[secret]" }

// GoString implements [fmt.GoStringer].
func (Value) GoString() string { return "[secret]" }

// ErrExists is returned by [Add] for a name that is taken.
var ErrExists = errors.New("there is already a secret with this name")

// UnknownError means that the user has no secret with that name.
type UnknownError struct{ Name string }

func (e *UnknownError) Error() string { return fmt.Sprintf("there is no secret named %q", e.Name) }

// List returns the secrets by name.
func List() ([]Secret, error) {
	all, err := read()
	if err != nil {
		return nil, fmt.Errorf("read the list of secrets: %w", err)
	}
	slices.SortFunc(all, func(a, b Secret) int { return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)) })
	return all, nil
}

// Find returns the secret with that name. Small and capital letters are the same, as in the
// environment of a program on Windows.
func Find(name string) (Secret, error) {
	all, err := List()
	if err != nil {
		return Secret{}, err
	}
	if i := index(all, name); i >= 0 {
		return all[i], nil
	}
	return Secret{}, &UnknownError{name}
}

func index(all []Secret, name string) int {
	return slices.IndexFunc(all, func(s Secret) bool { return strings.EqualFold(s.Name, name) })
}

// Add saves a new secret. Its Entry is not used.
func Add(s Secret, value string) error {
	if err := errors.Join(checkName(s.Name), checkValue(value)); err != nil {
		return err
	}
	return change(func(all []Secret) error {
		if index(all, s.Name) >= 0 {
			return fmt.Errorf("%w: %s", ErrExists, s.Name)
		}
		return save(append(all, Secret{}), len(all), s, value)
	})
}

// Update changes the rules and the description of a secret. An empty value keeps the old one.
func Update(s Secret, value string) error {
	if value != "" {
		if err := checkValue(value); err != nil {
			return err
		}
	}
	old := ""
	err := change(func(all []Secret) error {
		i := index(all, s.Name)
		if i < 0 {
			return &UnknownError{s.Name}
		}
		s.Name, s.Entry = all[i].Name, all[i].Entry
		if value != "" {
			old = all[i].Entry
		}
		return save(all, i, s, value)
	})
	if err != nil || old == "" {
		return err
	}
	if err := config.Keyring().Delete(service, old); err != nil {
		slog.Warn("the old value of a secret is still in the keyring", "entry", old, "err", err)
	}
	return nil
}

// save puts s at a place of the list, with value in the keyring if there is one.
func save(all []Secret, at int, s Secret, value string) error {
	s.Description = strings.TrimSpace(s.Description)
	if err := checkDescription(s.Description); err != nil {
		return err
	}
	var err error
	if s.Sites, err = plainSites(s.Sites); err != nil {
		return err
	}
	if value != "" {
		s.Entry = newEntry(s.Name)
		mask.Add(s.Name, value)
		if err := config.Keyring().Set(service, s.Entry, value); err != nil {
			return keyringError("save", err)
		}
	}
	all[at] = s
	if err := write(all); err != nil {
		if value != "" {
			err = errors.Join(err, config.Keyring().Delete(service, s.Entry))
		}
		return fmt.Errorf("save the list of secrets: %w", err)
	}
	return nil
}

// Remove deletes a secret and its value. If the keyring does not delete the value, the secret
// stays, so that the user can try again.
func Remove(name string) error {
	return change(func(all []Secret) error {
		i := index(all, name)
		if i < 0 {
			return &UnknownError{name}
		}
		if err := config.Keyring().Delete(service, all[i].Entry); err != nil {
			return keyringError("delete", err)
		}
		return write(slices.Delete(all, i, i+1))
	})
}

// Open returns the value of a secret, which is masked from then on.
func Open(s Secret) (Value, error) {
	text, err := config.Keyring().Get(service, s.Entry)
	if errors.Is(err, keyring.ErrNotFound) {
		return Value{}, fmt.Errorf("the value of %s is no longer in the keychain of this system. The user has to save it again", s.Name)
	}
	if err != nil {
		return Value{}, keyringError("read", err)
	}
	if err := checkValue(text); err != nil {
		return Value{}, fmt.Errorf("the value of %s in the keychain can't be used: %w", s.Name, err)
	}
	mask.Add(s.Name, text)
	return Value{func() string { return text }}, nil
}

// masked has the entries whose values this process masks.
var masked sync.Map

// Load is [List], and masks the values of all of them from then on, also of those that nobody
// uses. It returns the list also with an error, which then says which ones are not masked.
func Load() ([]Secret, error) {
	all, err := List()
	if err != nil {
		return nil, err
	}
	var failed []error
	for _, s := range all {
		if _, done := masked.Load(s.Entry); done {
			continue
		}
		if _, err := Open(s); err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", s.Name, err))
			continue
		}
		masked.Store(s.Entry, true)
	}
	return all, errors.Join(failed...)
}

var nameForm = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

func checkName(name string) error {
	if !nameForm.MatchString(name) {
		return errors.New("the name of a secret has up to 64 letters, digits and underscores, and starts with no digit, such as GH_TOKEN")
	}
	if strings.HasPrefix(strings.ToUpper(name), "MUXON_") {
		return errors.New("names that start with MUXON_ are for muxon itself")
	}
	return nil
}

func checkValue(value string) error {
	switch {
	case len(value) < mask.Shortest:
		return fmt.Errorf("a secret needs at least %d characters. muxon can't hide a shorter one in the output of a program", mask.Shortest)
	case strings.ContainsRune(value, 0) || !utf8.ValidString(value):
		return errors.New("a secret has to be text. For other data, save it as base64")
	}
	return nil
}

func checkDescription(text string) error {
	if utf8.RuneCountInString(text) > maxDescription {
		return fmt.Errorf("a description has at most %d characters, because the model reads it with every request", maxDescription)
	}
	if strings.ContainsFunc(text, unicode.IsControl) {
		return errors.New("a description is one line of text")
	}
	return nil
}

// plainSites returns the sites of addresses, each once. Without http:// or https:// it is the
// latter.
func plainSites(addresses []string) ([]string, error) {
	var sites []string
	for _, raw := range addresses {
		if raw = strings.TrimSpace(raw); raw == "" {
			continue
		}
		whole := raw
		if !strings.Contains(raw, "://") {
			whole = "https://" + raw
		}
		address, err := security.ParseAddress(whole)
		if err != nil {
			return nil, fmt.Errorf("the website %q can't be used: %w", raw, err)
		}
		if strings.Contains(address.Site(), "*") {
			return nil, fmt.Errorf("the website %q can't be used: name each site, without *", raw)
		}
		if site := address.Site(); !slices.Contains(sites, site) {
			sites = append(sites, site)
		}
	}
	return sites, nil
}

// keyringError says what the user can do when the keyring does not work.
func keyringError(action string, err error) error {
	if errors.Is(err, keyring.ErrSetDataTooBig) {
		return errors.New("the value is too long for the keychain of this system. Keep it in a file that only you can read, and give the program the path of that file")
	}
	return fmt.Errorf("could not %s the value, because the keychain of this system did not work: %s. "+
		"On Linux it takes a running and unlocked Secret Service, such as GNOME Keyring or KeePassXC, which servers and WSL often don't have. "+
		"muxon never writes a secret into a file. Without a keychain, use the sign-in of the program that needs it", action, mask.Text(err.Error()))
}
