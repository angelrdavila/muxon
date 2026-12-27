// Package cache keeps loaded values for a while.
package cache

import (
	"context"
	"sync"
	"time"
)

// LoadFunc fetches the value of a key.
type LoadFunc[V any] func(ctx context.Context, key string) (V, error)

type entry[V any] struct {
	value   V
	expires time.Time
}

// Cache is a loading cache. It is safe for concurrent use.
type Cache[V any] struct {
	load LoadFunc[V]
	ttl  time.Duration

	mu      sync.Mutex
	entries map[string]entry[V]
}

// New returns a cache that fills itself with load and keeps values for ttl.
func New[V any](ttl time.Duration, load LoadFunc[V]) *Cache[V] {
	return &Cache[V]{load: load, ttl: ttl, entries: map[string]entry[V]{}}
}

// Get returns the cached value of key, or loads it.
func (c *Cache[V]) Get(ctx context.Context, key string) (V, error) {
	c.mu.Lock()
	e, ok := c.entries[key]
	c.mu.Unlock()
	if ok && time.Now().Before(e.expires) {
		return e.value, nil
	}
	value, err := c.load(ctx, key)
	if err != nil {
		var zero V
		return zero, err
	}
	c.mu.Lock()
	c.entries[key] = entry[V]{value: value, expires: time.Now().Add(c.ttl)}
	c.mu.Unlock()
	return value, nil
}

// Invalidate drops the value of key.
func (c *Cache[V]) Invalidate(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, key)
}

// Len returns the number of values that haven't expired.
func (c *Cache[V]) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	now := time.Now()
	for _, e := range c.entries {
		if now.Before(e.expires) {
			n++
		}
	}
	return n
}
