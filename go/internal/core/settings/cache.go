package settings

import (
	"sync"
	"time"
)

// cacheTTL bounds how stale a setting read can be on an instance that did not serve the PATCH. There is no Redis
// (spec: single Postgres), so instances converge by TTL; the writing instance invalidates immediately.
const cacheTTL = 5 * time.Second

type cacheEntry struct {
	raw   []byte
	found bool
	exp   time.Time
}

type valueCache struct {
	mu sync.Mutex
	m  map[string]cacheEntry
}

func (c *valueCache) get(key string) (raw []byte, found, hit bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || time.Now().After(e.exp) {
		return nil, false, false
	}
	return e.raw, e.found, true
}

func (c *valueCache) put(key string, raw []byte, found bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]cacheEntry{}
	}
	c.m[key] = cacheEntry{raw: raw, found: found, exp: time.Now().Add(cacheTTL)}
}

func (c *valueCache) invalidate() {
	c.mu.Lock()
	c.m = nil
	c.mu.Unlock()
}
