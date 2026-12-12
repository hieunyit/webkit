//go:build e2e

// Package e2edep embeds the manifest of the e2e-only dependency fixture (see plugin.yaml).
package e2edep

import _ "embed"

// Manifest is plugins/_e2edep/plugin.yaml.
//
//go:embed plugin.yaml
var Manifest []byte
