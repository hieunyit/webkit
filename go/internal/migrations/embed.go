// Package migrations embeds the framework's core SQL migrations (schema `core`, one goose version table).
package migrations

import (
	"embed"
	"io/fs"
)

//go:embed core/*.sql
var coreFS embed.FS

// Core returns the core migrations at FS root. Files are numbered by range per owner (see docs/en/ARCHITECTURE.md).
func Core() fs.FS {
	s, err := fs.Sub(coreFS, "core")
	if err != nil {
		panic(err)
	}
	return s
}
