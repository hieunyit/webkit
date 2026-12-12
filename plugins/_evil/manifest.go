// Package evil embeds the manifest of the anti-exploit fixture plugin (TEST ONLY; see plugin.yaml).
package evil

import _ "embed"

// Manifest is plugins/_evil/plugin.yaml (port 1 is replaced by the test with its egress server port).
//
//go:embed plugin.yaml
var Manifest []byte
