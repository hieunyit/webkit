package pluginlint

import "testing"

// TestR_1_SeverityByIsolation: trusted plugins get warnings only; isolated plugins get errors only for the dangerous
// set (plugin-contract §R.3).
func TestR_1_SeverityByIsolation(t *testing.T) {
	dangerous := []string{
		`import "unsafe" is forbidden in plugins: unsafe breaks memory isolation`,
		`import "C" is forbidden in plugins: cgo is not allowed in plugins`,
		`//go:linkname is not allowed in plugins (it reaches unexported core symbols)`,
		`x.s: non-Go source in a plugin package is not allowed (assembly/cgo bypasses the analyzer)`,
		`build constraints are not allowed in plugins (//go:build !cgo): every plugin file must be analyzed as built`,
		`os.Getenv is forbidden in plugins: read secrets with Deps.Secrets.Get`,
		`os.ReadFile outside the temp dir is forbidden in plugins: use os.MkdirTemp`,
		`import "github.com/hieunyit/webkit/go/platform/config" is forbidden in plugins: only go/module and the plugin-safe go/platform packages (…) may be imported`,
		`import "github.com/hieunyit/webkit/go/webkit" is forbidden in plugins: only go/module and the plugin-safe go/platform packages (…) may be imported`,
		`github.com/jackc/pgx/v5.Connect is forbidden in plugins: use Deps.DB (the plugin's isolated pool)`,
		`import "database/sql" is forbidden in plugins: use Deps.DB (the plugin's isolated pool)`,
		`import "github.com/pressly/goose/v3" is forbidden in plugins: goose opens databases`,
		`net/http.DefaultClient is forbidden in plugins: use Deps.HTTP (egress allowlist)`,
		`net.Dial is forbidden in plugins: use Deps.HTTP (egress allowlist)`,
		`constructing net/http.Client is forbidden in plugins: use Deps.HTTP`,
		`net/http.ServerContextKey is forbidden in plugins: the request context's *http.Server belongs to the core`,
		`import "reflect" is forbidden in plugins: reflection reaches unexported state of core values (C2)`,
		`import "os/exec" is forbidden in plugins: plugins must not start processes`,
		`runtime/debug.WriteHeapDump is forbidden in plugins: plugins must not dump process memory`,
	}
	warnings := []string{
		`bare go statement is forbidden in plugins: start goroutines with Deps.Go`,
		`import "runtime/debug" is forbidden in plugins: runtime/debug changes runtime limits`,
		`import "encoding/gob" is forbidden in plugins: gob decodes into arbitrary registered types`,
		`import "debug/elf" is forbidden in plugins: debug/* reads binaries`,
		`import "github.com/google/uuid" is not declared: list its module in plugin.yaml ` + "`dependencies:`",
		`import "github.com/hieunyit/webkit/go/testkit" is forbidden in plugins: only go/module and the plugin-safe go/platform packages (…) may be imported`,
		`import "github.com/hieunyit/webkit/plugins/b/backend" reaches into plugin "b": call it through a service`,
		`os.Exit is forbidden in plugins: plugins must not stop the server`,
		`log.Fatalf is forbidden in plugins: plugins must not stop the server (return an error)`,
		`runtime/debug.SetGCPercent is forbidden in plugins: plugins must not change runtime limits`,
		`github.com/hieunyit/webkit/go/platform/errors.Register: a plugin may only register constant error codes prefixed with "x."`,
	}
	for _, m := range dangerous {
		if got := Severity("isolated", m); got != SeverityError {
			t.Errorf("isolated %q: %s, want error", m, got)
		}
		if got := Severity("trusted", m); got != SeverityWarning {
			t.Errorf("trusted %q: %s, want warning", m, got)
		}
	}
	for _, m := range warnings {
		if got := Severity("isolated", m); got != SeverityWarning {
			t.Errorf("isolated %q: %s, want warning", m, got)
		}
	}
	isolationFlag = "a=trusted;b=isolated"
	defer func() { isolationFlag = "" }()
	if isolationOf("a") != "trusted" || isolationOf("b") != "isolated" || isolationOf("c") != "isolated" {
		t.Fatal("isolationOf")
	}
}
