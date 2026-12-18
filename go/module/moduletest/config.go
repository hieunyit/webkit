package moduletest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"sync"

	"github.com/hieunyit/webkit/go/module"
)

// Config is a module.ConfigSection over a map, for code that reads Deps.Config: Kit.Config.Set("dx_echo_url", url).
// Decode round-trips the map through JSON into the target (a strict decode: an unknown field is an error, like the
// core's). String, Bool and Int return the default when the key is missing or has another type.
type Config struct {
	mu sync.Mutex
	m  map[string]any
}

// NewConfig returns a Config holding values (copied).
func NewConfig(values map[string]any) *Config {
	c := &Config{m: map[string]any{}}
	for k, v := range values {
		c.m[k] = v
	}
	return c
}

// Set stores one value.
func (c *Config) Set(key string, value any) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.m[key] = value
}

// Decode implements module.ConfigSection.
func (c *Config) Decode(into any) error {
	c.mu.Lock()
	b, err := json.Marshal(c.m)
	c.mu.Unlock()
	if err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("moduletest: config: %w", err)
	}
	return nil
}

func (c *Config) get(key string) (any, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[key]
	return v, ok
}

// String implements module.ConfigSection.
func (c *Config) String(key, def string) string {
	if v, ok := c.get(key); ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return def
}

// Bool implements module.ConfigSection.
func (c *Config) Bool(key string, def bool) bool {
	if v, ok := c.get(key); ok {
		if b, ok := v.(bool); ok {
			return b
		}
	}
	return def
}

// Int implements module.ConfigSection.
func (c *Config) Int(key string, def int) int {
	if v, ok := c.get(key); ok {
		switch n := v.(type) {
		case int:
			return n
		case int64:
			return int(n)
		case float64:
			return int(n)
		case string:
			if i, err := strconv.Atoi(n); err == nil {
				return i
			}
		}
	}
	return def
}

var _ module.ConfigSection = (*Config)(nil)
