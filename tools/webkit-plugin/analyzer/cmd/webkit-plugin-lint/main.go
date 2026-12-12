// Command webkit-plugin-lint runs the plugin static analyzers (PLATFORM-EXT-PLAN 1.9.4) over plugin backend packages.
//
// Run it from the repository root on the plugin packages, e.g.
//
//	webkit-plugin-lint -json ./plugins/...
//
// webkitplugin diagnostics are errors (CI fails); webkitplugingo diagnostics are warnings. `webkit-plugin check`
// builds and runs this binary and does the classification.
package main

import (
	"golang.org/x/tools/go/analysis/multichecker"

	"github.com/hieunyit/webkit/tools/webkit-plugin/analyzer/pluginlint"
)

func main() { multichecker.Main(pluginlint.Analyzer, pluginlint.GoAnalyzer) }
