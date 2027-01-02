package config

import (
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/zalando/go-keyring"
)

const keyringService = "muxon"

// SecretStore saves provider keys outside the repo and traces.
type SecretStore interface {
	Set(service, user, secret string) error
	Get(service, user string) (string, error)
	Delete(service, user string) error
}

type osKeyring struct{}

func (osKeyring) Set(service, user, secret string) error {
	return keyring.Set(service, user, secret)
}

func (osKeyring) Get(service, user string) (string, error) {
	return keyring.Get(service, user)
}

func (osKeyring) Delete(service, user string) error {
	if err := keyring.Delete(service, user); err != nil && !errors.Is(err, keyring.ErrNotFound) {
		return err
	}
	return nil
}

type memoryKeyring struct {
	mu sync.Mutex
	m  map[string]string
}

func (m *memoryKeyring) Set(service, user, secret string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.m == nil {
		m.m = map[string]string{}
	}
	m.m[service+"\x00"+user] = secret
	return nil
}

func (m *memoryKeyring) Get(service, user string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.m[service+"\x00"+user]
	if !ok || v == "" {
		return "", keyring.ErrNotFound
	}
	return v, nil
}

func (m *memoryKeyring) Delete(service, user string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.m, service+"\x00"+user)
	return nil
}

var secrets SecretStore = osKeyring{}

// SetSecretStore replaces the keyring. Tests must not call the OS keychain.
func SetSecretStore(s SecretStore) {
	if s == nil {
		secrets = osKeyring{}
		return
	}
	secrets = s
}

// Keyring returns the store that muxon uses.
func Keyring() SecretStore { return secrets }

// NewMemoryKeyring returns an in-memory store for tests.
func NewMemoryKeyring() SecretStore {
	return &memoryKeyring{}
}

// StoreProviderKey saves a provider key in the keyring.
func StoreProviderKey(providerID, secret string) error {
	if providerID == "" || secret == "" {
		return fmt.Errorf("provider and key are required")
	}
	return secrets.Set(keyringService, providerID, secret)
}

// DeleteProviderKey removes a provider key from the keyring, if it is there.
func DeleteProviderKey(providerID string) error {
	return secrets.Delete(keyringService, providerID)
}

// KeySource says where muxon found the key of a provider.
type KeySource string

// The places of a key, in the order in which muxon looks.
const (
	KeyNotFound   KeySource = ""
	KeyInEnv      KeySource = "environment"
	KeyInKeyring  KeySource = "keyring"
	KeyInOpenCode KeySource = "opencode"
)

// SavedProviderKey returns the key that the keyring has for a provider, or "".
func SavedProviderKey(providerID string) (string, error) {
	if providerID == "" {
		return "", nil
	}
	key, err := secrets.Get(keyringService, providerID)
	if errors.Is(err, keyring.ErrNotFound) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read the keyring: %w", err)
	}
	return key, nil
}

// FindProviderKey returns the key of a provider and its place. An error says that a
// place could not be read, and comes only without a key.
func FindProviderKey(envName, providerID string) (string, KeySource, error) {
	if envName != "" {
		if key := os.Getenv(envName); key != "" {
			return key, KeyInEnv, nil
		}
	}
	key, keyringErr := SavedProviderKey(providerID)
	if key != "" {
		return key, KeyInKeyring, nil
	}
	key, err := OpenCodeAuthKey(providerID)
	if key != "" {
		return key, KeyInOpenCode, nil
	}
	return "", KeyNotFound, errors.Join(keyringErr, err)
}

// ResolveProviderKey is [FindProviderKey] for callers that need a key.
func ResolveProviderKey(envName, providerID string) (string, error) {
	key, _, err := FindProviderKey(envName, providerID)
	if key != "" {
		return key, nil
	}
	missing := "missing API key"
	if envName != "" {
		missing += ": set " + envName
	}
	if err != nil {
		return "", fmt.Errorf("%s: %w", missing, err)
	}
	return "", errors.New(missing)
}
