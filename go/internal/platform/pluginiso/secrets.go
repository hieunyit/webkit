package pluginiso

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/hieunyit/webkit/go/module"
)

// Secrets is module.SecretReader for one plugin: only the WEBKIT_PLUGIN_<ID>_* variables listed in
// capabilities.secrets, never the plugin's DB credentials (those belong to the core, which opens the pool).
type Secrets struct {
	ID       string
	Declared []string            // full names, WEBKIT_PLUGIN_<ID>_*
	Getenv   func(string) string // default os.Getenv
	// DeclaredFn, when set, replaces Declared with the effective (approved) capabilities.secrets (P7, review H3).
	DeclaredFn func() []string
	// PluginIDs returns the ids of every plugin of the build (nil = none known). A name inside the env namespace of
	// a plugin whose id extends ID (inv_x for inv) belongs to that plugin and is refused (COR-06).
	PluginIDs func() []string
}

// EnvOwner returns the plugin among ids whose WEBKIT_PLUGIN_<ID>_ prefix is the longest one of name ("" when none):
// with plugins inv and inv_x, WEBKIT_PLUGIN_INV_X_TOKEN belongs to inv_x (COR-06).
func EnvOwner(name string, ids []string) string {
	owner := ""
	for _, id := range ids {
		if strings.HasPrefix(name, EnvPrefix(id)) && len(id) > len(owner) {
			owner = id
		}
	}
	return owner
}

// Get returns the value of name, the full variable name or its suffix after WEBKIT_PLUGIN_<ID>_ ("" when unset).
func (s Secrets) Get(name string) (string, error) {
	prefix := EnvPrefix(s.ID)
	full := name
	if !strings.HasPrefix(full, prefix) {
		full = prefix + name
	}
	declared := s.Declared
	if s.DeclaredFn != nil {
		declared = s.DeclaredFn()
	}
	if full == PasswordEnv(s.ID) || full == URLEnv(s.ID) || module.IsPluginDBCredentialEnv(full) || !slices.Contains(declared, full) {
		return "", fmt.Errorf("%w: %s", module.ErrSecretNotDeclared, name)
	}
	if s.PluginIDs != nil {
		if owner := EnvOwner(full, append(slices.Clone(s.PluginIDs()), s.ID)); owner != s.ID {
			return "", fmt.Errorf("%w: %s belongs to plugin %s", module.ErrSecretNotDeclared, name, owner)
		}
	}
	get := s.Getenv
	if get == nil {
		get = os.Getenv
	}
	return get(full), nil
}
