// Package securepolicy holds the built-in session and password limits, and what applies when the stored policy cannot
// be read. auth enforces these values and settings reports them, so both take them from here.
package securepolicy

import "time"

const (
	IdleTimeout   = 30 * time.Minute
	AbsTimeout    = 12 * time.Hour
	MinWithMFA    = 8
	MinWithoutMFA = 15
)

// Stricter returns the shorter of the configured limit and the built-in one; 0 means none is configured.
func Stricter(configured, builtin time.Duration) time.Duration {
	if configured <= 0 {
		return builtin
	}
	return min(configured, builtin)
}
