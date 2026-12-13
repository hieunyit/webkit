package pluginlint_test

import (
	"testing"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/analysis/analysistest"

	"github.com/hieunyit/webkit/tools/webkit-plugin/analyzer/pluginlint"
)

// TestP_P3_Analyzer runs each fixture package (testdata/src/example.com/app/plugins/<name>/backend) through the
// analyzer; `// want` comments list the expected diagnostics and any other diagnostic fails the case. "good" has none.
func TestP_P3_Analyzer(t *testing.T) {
	cases := []struct {
		name     string
		analyzer *analysis.Analyzer
		pkg      string
	}{
		{"good: pgx types, Deps.HTTP, temp files, env in _test.go", pluginlint.Analyzer, "good"},
		{"good: no goroutine warnings", pluginlint.GoAnalyzer, "good"},
		{"bad imports: exec, syscall, unsafe, plugin, database/sql, core internals, other plugin, linkname", pluginlint.Analyzer, "badimports"},
		{"bad calls: env, raw network, http.DefaultClient/Get/Post, direct pgx, runtime limits, exit", pluginlint.Analyzer, "badcalls"},
		{"bad files: writes/reads outside the temp dir", pluginlint.Analyzer, "badfiles"},
		{"P6 bad net/fs: zero-value or embedded clients/dialers/transports, DefaultResolver, http.Dir/ServeFile", pluginlint.Analyzer, "badnet"},
		{"error: bare go statements", pluginlint.GoAnalyzer, "goroutines"},
	}
	dir := analysistest.TestData()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			analysistest.Run(t, dir, tc.analyzer, "example.com/app/plugins/"+tc.pkg+"/backend")
		})
	}
}

// TestP_P3_AnalyzerGoodHasNoErrors makes the "good" fixture's cleanliness explicit (not only via absent wants).
func TestP_P3_AnalyzerGoodHasNoErrors(t *testing.T) {
	res := analysistest.Run(t, analysistest.TestData(), pluginlint.Analyzer, "example.com/app/plugins/good/backend")
	for _, r := range res {
		if len(r.Diagnostics) != 0 {
			t.Fatalf("good fixture: %d diagnostics: %v", len(r.Diagnostics), r.Diagnostics)
		}
	}
}

// TestP_7_AnalyzerReviewPoC replays the PLUGIN-SECURITY-REVIEW C2 proof of concept (config.MustLoad + db.Connect,
// reflect into the Deps wrappers, httputil reverse proxy, temp-variable reassignment, httptest, net.FileConn over
// os.NewFile, page-token key, overwriting a core error code): every escape must be reported (`// want`).
func TestP_7_AnalyzerReviewPoC(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), pluginlint.Analyzer, "example.com/app/plugins/psrpoc/backend")
}

func init() {
	// the plugin.yaml `dependencies:` of each fixture (webkit-plugin check passes them the same way)
	_ = pluginlint.Analyzer.Flags.Set("deps", "good=github.com/jackc/pgx/v5;badcalls=github.com/jackc/pgx/v5;"+
		"badimports=github.com/jackc/pgx/v5;badnet=github.com/jackc/pgx/v5;psrpoc=github.com/jackc/pgx/v5;"+
		"psr2poc=golang.org/x/oauth2,github.com/pressly/goose/v3,github.com/prometheus/procfs;t4poc=golang.org/x/oauth2;t4good=golang.org/x/oauth2")
}

// TestP_7_AnalyzerReReviewPoC replays the P7 re-review PoC (note 1): procfs environment, goose.OpenDBWithDriver,
// oauth2.NewClient(ctx, nil), http.ServerContextKey/LocalAddrContextKey and an undeclared third-party module are all
// reported, even when the dangerous modules are listed in dependencies.
func TestP_7_AnalyzerReReviewPoC(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), pluginlint.Analyzer, "example.com/app/plugins/psr2poc/backend")
}

// TestP_7_AnalyzerBuildConstraints: a `//go:build !cgo` file (the re-review PoC) is reported when the analysis runs
// with cgo on (it is excluded, so it was never checked), and any build constraint is reported when it is included.
func TestP_7_AnalyzerBuildConstraints(t *testing.T) {
	t.Setenv("CGO_ENABLED", "1")
	analysistest.Run(t, analysistest.TestData(), pluginlint.Analyzer, "example.com/app/plugins/buildtags/backend")
}

// TestT_4_AnalyzerBypasses replays the bypasses of EXTERNAL-7 §3.2 and the variants found while fixing them: each one
// compiles, reads a host file or opens an unrestricted client, and must be reported.
func TestT_4_AnalyzerBypasses(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), pluginlint.Analyzer, "example.com/app/plugins/t4poc/backend")
}

// TestT_4_AnalyzerLegitimate: the supported patterns next to those bypasses stay free of findings.
func TestT_4_AnalyzerLegitimate(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), pluginlint.Analyzer, "example.com/app/plugins/t4good/backend")
}
