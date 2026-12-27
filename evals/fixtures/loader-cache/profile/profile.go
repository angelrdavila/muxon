// Package profile serves user profiles from a slow backend.
package profile

import (
	"context"
	"fmt"
	"time"

	"example.com/profiles/cache"
)

const profileTTL = 5 * time.Minute

// Profile is what we show about a user.
type Profile struct {
	ID   string
	Name string
}

// Backend stores profiles.
type Backend interface {
	Fetch(ctx context.Context, id string) (Profile, error)
	Rename(ctx context.Context, id, name string) error
}

// Service caches a backend.
type Service struct {
	backend Backend
	cache   *cache.Cache[Profile]
}

// NewService returns a service in front of backend.
func NewService(backend Backend) *Service {
	return &Service{backend: backend, cache: cache.New(profileTTL, backend.Fetch)}
}

// Get returns a profile that is at most five minutes old.
func (s *Service) Get(ctx context.Context, id string) (Profile, error) {
	p, err := s.cache.Get(ctx, id)
	if err != nil {
		return Profile{}, fmt.Errorf("profile %s: %w", id, err)
	}
	return p, nil
}

// Rename changes a user's name. Later calls to Get see the new name.
func (s *Service) Rename(ctx context.Context, id, name string) error {
	if err := s.backend.Rename(ctx, id, name); err != nil {
		return fmt.Errorf("rename %s: %w", id, err)
	}
	s.cache.Invalidate(id)
	return nil
}
