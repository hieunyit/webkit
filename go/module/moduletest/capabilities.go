package moduletest

import (
	"slices"
	"sync"

	"github.com/hieunyit/webkit/go/module"
)

// Capabilities is a fake approval set (what the core answers in Deps.Capabilities): start from the manifest or from
// a list of names, then Grant / Revoke to model an approval or a revocation between two calls of the code under
// test.
//
//	caps := moduletest.NewCapabilities(module.CapUsersDirectory)
//	deps := module.Deps{Capabilities: caps.Set()}
//	caps.Revoke(module.CapUsersDirectory) // the next Require returns a *module.PermissionError
type Capabilities struct {
	mu      sync.Mutex
	base    module.Capabilities
	granted []string
	revoked []string
}

// NewCapabilities returns a set holding the named capabilities ("core_read:users_directory", "notify", ...).
func NewCapabilities(names ...string) *Capabilities {
	return &Capabilities{granted: slices.Clone(names)}
}

// CapabilitiesFromManifest returns a set holding what the manifest declares, as if the whole manifest was approved.
func CapabilitiesFromManifest(c module.Capabilities) *Capabilities { return &Capabilities{base: c} }

// Grant adds names to the approved set.
func (c *Capabilities) Grant(names ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, n := range names {
		c.revoked = slices.DeleteFunc(c.revoked, func(r string) bool { return r == n })
		if !slices.Contains(c.granted, n) {
			c.granted = append(c.granted, n)
		}
	}
}

// Revoke removes names from the approved set, even when the manifest declares them.
func (c *Capabilities) Revoke(names ...string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, n := range names {
		c.granted = slices.DeleteFunc(c.granted, func(g string) bool { return g == n })
		if !slices.Contains(c.revoked, n) {
			c.revoked = append(c.revoked, n)
		}
	}
}

// Has reports whether name is approved now.
func (c *Capabilities) Has(name string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if slices.Contains(c.revoked, name) {
		return false
	}
	return slices.Contains(c.granted, name) || c.base.Has(name)
}

// Set returns the value for module.Deps.Capabilities; it follows Grant and Revoke.
func (c *Capabilities) Set() module.CapabilitySet { return module.NewCapabilitySet(c.Has) }
