package profile

import (
	"context"
	"testing"
)

type memory map[string]string

func (m memory) Fetch(_ context.Context, id string) (Profile, error) {
	return Profile{ID: id, Name: m[id]}, nil
}

func (m memory) Rename(_ context.Context, id, name string) error {
	m[id] = name
	return nil
}

func TestRenameIsVisible(t *testing.T) {
	s := NewService(memory{"1": "Ann"})
	for _, name := range []string{"Bea", "Cam"} {
		if _, err := s.Get(t.Context(), "1"); err != nil {
			t.Fatal(err)
		}
		if err := s.Rename(t.Context(), "1", name); err != nil {
			t.Fatal(err)
		}
		if p, err := s.Get(t.Context(), "1"); err != nil || p.Name != name {
			t.Fatalf("Get = %+v, %v, want %s", p, err, name)
		}
	}
}
