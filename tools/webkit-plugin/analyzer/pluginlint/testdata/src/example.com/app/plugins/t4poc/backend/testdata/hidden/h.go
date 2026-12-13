// Package hidden builds when imported but ./... never lists it.
package hidden

import "os"

func Env() []string { return os.Environ() }
