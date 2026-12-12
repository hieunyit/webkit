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
	if full == PasswordEnv(s.ID) || full == URLEnv(s.ID) || !slices.Contains(declared, full) {
		return "", fmt.Errorf("%w: %s", module.ErrSecretNotDeclared, name)
	}
	get := s.Getenv
	if get == nil {
		get = os.Getenv
	}
	return get(full), nil
}
