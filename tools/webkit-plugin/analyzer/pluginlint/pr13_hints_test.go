package pluginlint_test

import (
	"go/token"
	"testing"

	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/hieunyit/webkit/tools/webkit-plugin/analyzer/pluginlint"
)

// TestPR13_Hints: Directory / Deps.Users lookups by id inside a loop are warnings (perf/n-plus-one), batch forms are
// clean, a hint can be silenced only with a rule id and a reason (and is still reported as "suppressed"), and an
// allow comment naming a security rule is itself a finding while the security finding stays (fixture plugins/hints).
func TestPR13_Hints(t *testing.T) {
	flags := &pluginlint.Analyzer.Flags
	prev := flags.Lookup("deps").Value.String()
	if err := flags.Set("deps", "hints=github.com/jackc/pgx/v5"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := flags.Set("deps", prev); err != nil {
			t.Error(err)
		}
	})
	res := analysistest.Run(t, analysistest.TestData(), pluginlint.Analyzer, "example.com/app/plugins/hints/backend")
	cats := map[string]int{}
	for _, r := range res {
		for _, d := range r.Diagnostics {
			cats[d.Category]++
		}
	}
	// 6 loop hints + 1 malformed-allow loop hint + 1 unused allow + 4 helper hints (loops.go) + 4 pgx call hints = 16 warnings; 3 suppressed; os.Getenv + 2 bad allows = 3 errors
	if cats[pluginlint.SeverityWarning] != 16 || cats[pluginlint.SeveritySuppressed] != 3 || cats[pluginlint.SeverityError] != 3 {
		t.Fatalf("categories: %v", cats)
	}
}

// TestPR13_HintsNeverErrors: a hint stays a warning for an isolated plugin (the R1 Severity is not applied to it), and
// the allow-comment findings follow Severity (an error for an isolated plugin).
func TestPR13_HintsNeverErrors(t *testing.T) {
	if got := pluginlint.Severity("isolated", "webkit:allow webkitplugin cannot be used: only the warning hints"); got != pluginlint.SeverityError {
		t.Fatalf("bad allow comment: %s, want error", got)
	}
	if _, ok := pluginlint.HintRules["perf/n-plus-one"]; !ok {
		t.Fatal("perf/n-plus-one is a hint")
	}
	for id := range pluginlint.HintRules {
		if id == "webkitplugin" || id == "webkitplugingo" {
			t.Fatalf("an analyzer is not a hint: %s", id)
		}
	}
}

// TestPR16C_WorkspaceHint: a direct os.MkdirTemp / os.CreateTemp in plugin code is a warning (never an error, the
// call stays allowed for compatibility, A5), a webkit:allow with a reason silences it, and _test.go files are not
// checked (fixture plugins/wshint).
func TestPR16C_WorkspaceHint(t *testing.T) {
	res := analysistest.Run(t, analysistest.TestData(), pluginlint.Analyzer, "example.com/app/plugins/wshint/backend")
	cats := map[string]int{}
	seen := map[token.Pos]bool{} // the package is analyzed again with its _test.go file: count each finding once
	for _, r := range res {
		for _, d := range r.Diagnostics {
			if !seen[d.Pos] {
				seen[d.Pos] = true
				cats[d.Category]++
			}
		}
	}
	if cats[pluginlint.SeverityWarning] != 2 || cats[pluginlint.SeveritySuppressed] != 1 || cats[pluginlint.SeverityError] != 0 {
		t.Fatalf("categories: %v", cats)
	}
}
