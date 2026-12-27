// Package cache keeps values that a loader fetched.
package cache

import "sync"

// Cache holds the last value loaded for each key.
type Cache struct {
	mu   sync.Mutex
	vals map[string]string
	load func(key string) string
}

// New returns a cache that loads missing values with load.
func New(load func(string) string) *Cache {
	return &Cache{vals: map[string]string{}, load: load}
}

// Get returns the value of key, and whether there is one.
func (c *Cache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.vals[key]
	return v, ok
}

// Set stores a value.
func (c *Cache) Set(key, v string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.vals[key] = v
}

// Refresh loads key again and stores what the loader returns.
func (c *Cache) Refresh(key string) {
	v := c.load(key)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.vals[key] = v
}
