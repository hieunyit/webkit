//go:build e2e

package main

import (
	e2edep "github.com/hieunyit/webkit/plugins/_e2edep/backend"
)

// The real e2e build (`go build -tags e2e ./cmd/server`, web/e2e/real/run.sh) adds a plugin that requires inventory,
// for the dependency-block flow of the Plugin UI. Never in a production build (no e2e tag).
func init() { extraPlugins = append(extraPlugins, e2edep.New()) }
