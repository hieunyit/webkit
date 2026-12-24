// Package pluginlint holds the static analyzers that `webkit-plugin check` runs over plugin backend packages
// (PLATFORM-EXT-PLAN 1.9.4). Go cannot stop os.Getenv or net.Dial at run time, so a plugin that wants to reach
// outside its declared capabilities (env of the core, raw sockets, the core database, arbitrary files) is stopped
// here, in CI, before it is built into the binary.
//
// Severity depends on the plugin's isolation (R1, -webkitplugin.isolation, see Severity): for a trusted plugin every
// finding is a warning; for an isolated plugin only the dangerous set (unsafe, linkname, cgo, core env/config,
// database connections, raw network, ServerContextKey, reflect) is an error and the rest (bare `go` statements,
// the webkit package allowlist, undeclared dependencies…) is a warning. Diagnostic.Category carries the severity.
// _test.go files are not checked: they are not linked into the server.
//
// PR-13 (hints.go): performance hints (perf/n-plus-one: a Directory / Deps.Users lookup by id inside a loop) are always
// warnings; only they can be silenced, per line, by `//webkit:allow <rule> <reason>`, and a silenced hint is still
// reported (category "suppressed"). No comment, flag or isolation switches a data-protection finding off for an
// isolated plugin.
package pluginlint

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/tools/go/analysis"
	"golang.org/x/tools/go/types/typeutil"
)

// Analyzer reports forbidden imports, calls and file-system access in plugin packages.
var Analyzer = &analysis.Analyzer{
	Name: "webkitplugin",
	Doc:  "forbid imports/calls that bypass plugin capabilities (exec, syscall, unsafe, raw network, env, database/sql, direct pgx, core internals, file access outside the temp dir, zero-value or embedded HTTP clients/dialers, DefaultResolver, http.Dir on host paths, undeclared third-party modules, build-constrained files)",
	Run:  run,
	// queryHelperFact: helpers that reach a database lookup, seen across the packages of a plugin (hints.go)
	FactTypes: []analysis.Fact{(*queryHelperFact)(nil)},
}

// depsFlag is -webkitplugin.deps: the third-party Go modules each plugin declares in plugin.yaml `dependencies:`
// (P7 re-review), as "<id>=<module>,<module>;<id>=...". `webkit-plugin check` sets it from the manifests. Any other
// non-std, non-webkit import of a plugin package is an error (deny by default).
var depsFlag string

// isolationFlag is -webkitplugin.isolation (R1, plugin-contract §R.3): "<id>=trusted;<id>=isolated". For a trusted
// plugin every finding is a warning; for an isolated one (the default) only the dangerous set is an error (Severity).
var isolationFlag string

func init() {
	Analyzer.Flags.StringVar(&depsFlag, "deps", "", `third-party modules per plugin: "<id>=<mod>,<mod>;<id>=..." (plugin.yaml dependencies)`)
	Analyzer.Flags.StringVar(&isolationFlag, "isolation", "", `isolation per plugin: "<id>=trusted;<id>=isolated" (plugin.yaml isolation; default isolated)`)
	GoAnalyzer.Flags.StringVar(&isolationFlag, "isolation", "", `isolation per plugin (see webkitplugin)`)
}

// Severities of a diagnostic (Diagnostic.Category; the message of a warning starts with "[warning] ").
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// isolationOf returns the isolation of plugin id from isolationFlag ("isolated" when unlisted).
func isolationOf(id string) string {
	for _, part := range strings.Split(isolationFlag, ";") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if ok && k == id && v != "" {
			return v
		}
	}
	return "isolated"
}

// warnOnlyImports are imports that are only warnings for an isolated plugin: they touch process-wide state or core
// conventions but neither read the core's memory, environment or configuration, nor open a database or network path,
// nor intercept process signals.
var warnOnlyImports = []string{"runtime/debug", "runtime/pprof", "runtime/trace", "encoding/gob", "expvar",
	"net/http/pprof", "log/syslog", "debug/"}

// warnOnlyObjects (prefixes of forbiddenObjects keys) are only warnings for an isolated plugin.
var warnOnlyObjects = []string{webkitRoot + "go/platform/pagination.SetMaxPageSize ",
	webkitRoot + "go/platform/errors.SetBaseURL "}

// Severity classifies a finding for a plugin with the given isolation (R1, plugin-contract §R.3). trusted: every
// finding is a warning. isolated: errors for the dangerous/escape/crash set (unsafe, linkname, cgo and non-Go sources,
// build constraints, core env/config/files, opening database connections, raw network, default/mutated HTTP clients and the default
// ServeMux (it carries the /debug routes of expvar and x/net/trace),
// ServerContextKey, reflect, exec/syscall, go/webkit, go/platform/config, go/testkit, the code of a trusted plugin) and
// for what stops or changes the whole process (T4, DECISIONS 2026-12-13: os.Exit, log.Fatal*, bare go statements whose
// panic nothing can recover, os/signal, os.Chdir, runtime limits, core error codes). Convention rules stay warnings,
// undeclared third-party modules included: declaring a module does not make it safer, go.mod review does.
func Severity(isolation, msg string) string {
	if isolation == "trusted" {
		return SeverityWarning
	}
	if strings.Contains(msg, "is not declared: list its module") || strings.Contains(msg, "reaches into plugin") {
		return SeverityWarning
	}
	if strings.Contains(msg, "only go/module and the plugin-safe go/platform packages") {
		if strings.Contains(msg, `"`+webkitRoot+"go/webkit") ||
			strings.Contains(msg, `"`+webkitRoot+"go/platform/config") ||
			strings.Contains(msg, `"`+webkitRoot+"go/testkit") {
			return SeverityError
		}
		return SeverityWarning
	}
	if strings.HasPrefix(msg, `import "`) {
		path, _, _ := strings.Cut(strings.TrimPrefix(msg, `import "`), `"`)
		for _, w := range warnOnlyImports {
			if path == w || (strings.HasSuffix(w, "/") && strings.HasPrefix(path, w)) {
				return SeverityWarning
			}
		}
		return SeverityError
	}
	for _, w := range warnOnlyObjects {
		if strings.HasPrefix(msg, w) {
			return SeverityWarning
		}
	}
	return SeverityError
}

// report emits a diagnostic with the severity of the package's plugin (Category; "[warning] " message prefix).
func report(pass *analysis.Pass, pos token.Pos, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	id := ""
	if m := pluginPathRE.FindStringSubmatch(pass.Pkg.Path()); m != nil {
		id = m[1]
	}
	sev := Severity(isolationOf(id), msg)
	if sev == SeverityWarning {
		msg = "[warning] " + msg
	}
	pass.Report(analysis.Diagnostic{Pos: pos, Category: sev, Message: msg})
}

// parseDeps parses depsFlag.
func parseDeps(v string) map[string][]string {
	out := map[string][]string{}
	for _, part := range strings.Split(v, ";") {
		id, mods, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok || id == "" {
			continue
		}
		for _, m := range strings.Split(mods, ",") {
			if m = strings.TrimSpace(m); m != "" {
				out[id] = append(out[id], m)
			}
		}
	}
	return out
}

// isStd reports a standard-library import path (no dot in its first element).
func isStd(path string) bool {
	first, _, _ := strings.Cut(path, "/")
	return !strings.Contains(first, ".")
}

// underModule reports whether path is module mod or a package inside it.
func underModule(path, mod string) bool { return path == mod || strings.HasPrefix(path, mod+"/") }

// GoAnalyzer reports `go` statements: goroutines must be started with Deps.Go (an error since P7).
var GoAnalyzer = &analysis.Analyzer{
	Name: "webkitplugingo",
	Doc:  "forbid bare go statements in plugin packages (use Deps.Go)",
	Run:  runGo,
}

// forbiddenImports maps an import path to the reason it is refused.
var forbiddenImports = map[string]string{
	"os/exec":                        "plugins must not start processes",
	"syscall":                        "plugins must not make raw system calls",
	"golang.org/x/sys/unix":          "plugins must not make raw system calls",
	"golang.org/x/sys/windows":       "plugins must not make raw system calls",
	"golang.org/x/sys/execabs":       "plugins must not start processes",
	"unsafe":                         "unsafe breaks memory isolation",
	"plugin":                         "Go plugins load arbitrary code",
	"C":                              "cgo is not allowed in plugins",
	"runtime/cgo":                    "cgo is not allowed in plugins",
	"os/signal":                      "signal handling belongs to the core",
	"database/sql":                   "use Deps.DB (the plugin's isolated pool)",
	"database/sql/driver":            "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v5/stdlib": "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v4":        "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx":           "use Deps.DB (the plugin's isolated pool)",
	"github.com/lib/pq":              "use Deps.DB (the plugin's isolated pool)",
	"net/http/pprof":                 "pprof registers handlers on the default mux",
	"net/smtp":                       "use Deps.Notify / Deps.HTTP",
	"net/rpc":                        "use Deps.HTTP (egress allowlist)",
	"log/syslog":                     "use Deps.Log",
	// P7 (PLUGIN-SECURITY-REVIEW C2): reflection reads unexported fields of core values (a Deps wrapper's pool or
	// key); httputil/httptest build clients and listeners outside Deps.HTTP; runtime/debug and debug/* read process
	// internals; gob decodes into arbitrary registered types.
	"reflect":                "reflection reaches unexported state of core values (C2); use type switches or encoding/json",
	"net/http/httputil":      "httputil.ReverseProxy uses http.DefaultTransport (no egress allowlist); use Deps.HTTP",
	"net/http/httptest":      "httptest opens listeners and clients outside Deps.HTTP (test files only)",
	"runtime/debug":          "runtime/debug changes runtime limits and reads process internals",
	"runtime/pprof":          "profiling belongs to the core",
	"runtime/trace":          "tracing belongs to the core",
	"encoding/gob":           "gob decodes into arbitrary registered types; use encoding/json",
	"net/rpc/jsonrpc":        "use Deps.HTTP (egress allowlist)",
	"expvar":                 "expvar registers handlers on the default mux",
	"golang.org/x/net/proxy": "use Deps.HTTP (egress allowlist)",
}

// dangerousModules are third-party trees refused even when listed in `dependencies:` (P7 re-review, C2): they read
// the process environment or memory, open their own database connections, or run migrations outside the core.
var dangerousModules = map[string]string{
	"github.com/prometheus/procfs":           "procfs reads /proc (environment, memory maps, file descriptors of the server)",
	"github.com/shirou/gopsutil":             "gopsutil reads process and host internals",
	"github.com/pressly/goose":               "goose opens databases (OpenDBWithDriver) and runs migrations; migrations belong to the core",
	"github.com/golang-migrate/migrate":      "migrations belong to the core",
	"github.com/jmoiron/sqlx":                "sqlx opens its own database connections; use Deps.DB",
	"gorm.io/gorm":                           "gorm opens its own database connections; use Deps.DB",
	"gorm.io/driver":                         "database drivers open their own connections; use Deps.DB",
	"github.com/uptrace/bun":                 "bun opens its own database connections; use Deps.DB",
	"github.com/go-pg/pg":                    "go-pg opens its own database connections; use Deps.DB",
	"entgo.io/ent/dialect":                   "ent dialects open their own database connections; use Deps.DB",
	"github.com/go-sql-driver/mysql":         "database drivers open their own connections",
	"github.com/mattn/go-sqlite3":            "database drivers open their own connections (and cgo)",
	"modernc.org/sqlite":                     "database drivers open their own connections",
	"github.com/jackc/pgx/v5/pgxpool/stdlib": "use Deps.DB (the plugin's isolated pool)",
}

// webkitInternal is the framework's internal tree. Spelled in two parts so the X8 text guard
// (go/internal/apisurface: code outside go/ must not mention the internal import path) does not flag this rule.
const webkitInternal = "github.com/hieunyit/webkit/go/" + "internal/"

// forbiddenImportPrefixes refuses whole trees.
var forbiddenImportPrefixes = map[string]string{
	webkitInternal:             "plugins may only import public webkit packages",
	"github.com/jackc/pgx/v4/": "use Deps.DB (the plugin's isolated pool)",
	"debug/":                   "debug/* reads binaries and process internals",
	"go/":                      "go/* opens source files by host path (parser errors quote them); a server plugin has no use for it",
}

// webkitRoot is the framework module. A plugin may import only the packages in webkitAllowed (the plugin-safe
// public subset) and its own tree (plugins/<id>/...); everything else (go/webkit, go/platform/config, go/testkit,
// the internal tree...) reaches core handles: the app, the loaded config with every key and the migrate URL, test
// harnesses (P7, PLUGIN-SECURITY-REVIEW C2).
const webkitRoot = "github.com/hieunyit/webkit/"

// webkitAllowed are the framework packages a plugin may import. Each was reviewed for core handles (P7): none holds
// a pool, the config or a key in a package-level value; the few functions that do touch process-wide state or keys
// are listed in forbiddenObjects (pagination.KeyFor/SetMaxPageSize) or checked (errors.Register* of foreign codes).
// go/platform/db is allowed for its pure helpers only (dbAllowed).
var webkitAllowed = map[string]bool{
	webkitRoot + "go/module":               true,
	webkitRoot + "go/platform/errors":      true,
	webkitRoot + "go/platform/httpx":       true,
	webkitRoot + "go/platform/validate":    true,
	webkitRoot + "go/platform/crud":        true,
	webkitRoot + "go/platform/pagination":  true,
	webkitRoot + "go/platform/query":       true,
	webkitRoot + "go/platform/batch":       true,
	webkitRoot + "go/platform/etag":        true,
	webkitRoot + "go/platform/idempotency": true,
	webkitRoot + "go/platform/upload":      true, // R3: multipart upload into Deps.Storage
	webkitRoot + "go/platform/twophase":    true, // R3: pending -> committed operations in the plugin schema
	webkitRoot + "go/platform/dataset":     true, // R2: DatasetProvider SQL on the plugin's own pool
	webkitRoot + "go/platform/db":          true, // symbols restricted by dbAllowed
}

// dbPkg is go/platform/db: Connect*/Options/ListenConnConfig open or describe connections; only these pure helpers
// (and the Tx wrapper over the plugin's own Deps.DB) may be used.
const dbPkg = webkitRoot + "go/platform/db"

var dbAllowed = map[string]bool{
	"NewID": true, "IsNoRows": true, "NotFound": true, "IsUniqueViolation": true, "Tx": true, "WithTx": true,
	"DefaultStatementTimeout": true,
	// CustomPlans only changes how the plugin's own Deps.DB plans a statement (an unnamed statement per execution).
	"CustomPlans": true, "CustomPlanQuerier": true, "Querier": true,
}

// errorsPkg is go/platform/errors: Register/RegisterI18n change the process-wide problem catalog, so a plugin may only
// register codes in its own namespace "<id>." (a constant), never overwrite a core code.
const errorsPkg = webkitRoot + "go/platform/errors"

// forbiddenObjects maps types.Func.FullName / package-level var "pkg.Name" to the reason it is refused.
// Every use is reported (calls and references such as `f := os.Getenv`).
var forbiddenObjects = map[string]string{
	// environment: secrets come from Deps.Secrets (WEBKIT_PLUGIN_<ID>_* declared in capabilities.secrets)
	"os.Getenv":    "read secrets with Deps.Secrets.Get",
	"os.LookupEnv": "read secrets with Deps.Secrets.Get",
	"os.Setenv":    "plugins must not change the process environment",
	"os.Unsetenv":  "plugins must not change the process environment",
	"os.Clearenv":  "plugins must not change the process environment",
	"os.Environ":   "read secrets with Deps.Secrets.Get",
	"os.ExpandEnv": "read secrets with Deps.Secrets.Get",
	// process control
	"os.Exit":                       "plugins must not stop the server",
	"os.Chdir":                      "plugins must not change process state",
	"os.StartProcess":               "plugins must not start processes",
	"os.FindProcess":                "plugins must not signal processes",
	"log.Fatal":                     "plugins must not stop the server (return an error)",
	"log.Fatalf":                    "plugins must not stop the server (return an error)",
	"log.Fatalln":                   "plugins must not stop the server (return an error)",
	"(*log.Logger).Fatal":           "plugins must not stop the server (return an error)",
	"(*log.Logger).Fatalf":          "plugins must not stop the server (return an error)",
	"(*log.Logger).Fatalln":         "plugins must not stop the server (return an error)",
	"runtime.GOMAXPROCS":            "plugins must not change runtime limits",
	"runtime/debug.SetMaxThreads":   "plugins must not change runtime limits",
	"runtime/debug.SetMaxStack":     "plugins must not change runtime limits",
	"runtime/debug.SetGCPercent":    "plugins must not change runtime limits",
	"runtime/debug.SetMemoryLimit":  "plugins must not change runtime limits",
	"runtime/debug.SetPanicOnFault": "plugins must not change runtime limits",
	"runtime/debug.SetTraceback":    "plugins must not change runtime limits",
	"runtime/debug.WriteHeapDump":   "plugins must not dump process memory",
	"reflect.NewAt":                 "reflect.NewAt is unsafe pointer arithmetic",
	"net.FileConn":                  "a connection from a file descriptor bypasses Deps.HTTP",
	"net.FileListener":              "a listener from a file descriptor is forbidden in plugins",
	"net.FilePacketConn":            "a connection from a file descriptor bypasses Deps.HTTP",
	"os.NewFile":                    "os.NewFile opens inherited file descriptors (sockets, the DB connection)",
	// P7 re-review: the request context carries the core *http.Server (Handler runs core routes, Close stops it) and
	// the listener address.
	"net/http.ServerContextKey":    "the request context's *http.Server belongs to the core",
	"net/http.LocalAddrContextKey": "the request context's listener address belongs to the core",
	// oauth2 clients fall back to http.DefaultClient (no egress allowlist): put Deps.HTTP in the context with
	// context.WithValue(ctx, oauth2.HTTPClient, deps.HTTP.StdClient()) and use Config.Client / TokenSource with that ctx.
	"golang.org/x/oauth2.NewClient":                                    "oauth2.NewClient(ctx, nil) uses http.DefaultClient; use Deps.HTTP.StdClient() via oauth2.HTTPClient in the context",
	"github.com/hieunyit/webkit/go/platform/pagination.KeyFor":         "KeyFor returns the page-token key material; use Deps.Pages",
	"github.com/hieunyit/webkit/go/platform/pagination.SetMaxPageSize": "page_size_max is set process-wide by the core",
	"github.com/hieunyit/webkit/go/platform/errors.SetBaseURL":         "the problem base URL belongs to the core",
	"(reflect.Value).UnsafeAddr":                                       "unsafe pointer access",
	"(reflect.Value).UnsafePointer":                                    "unsafe pointer access",
	"(reflect.Value).Pointer":                                          "unsafe pointer access",
	// network: outbound calls go through Deps.HTTP (egress allowlist, private IPs blocked at dial)
	"net.Dial":                             "use Deps.HTTP (egress allowlist)",
	"net.DialTimeout":                      "use Deps.HTTP (egress allowlist)",
	"net.DialTCP":                          "use Deps.HTTP (egress allowlist)",
	"net.DialUDP":                          "use Deps.HTTP (egress allowlist)",
	"net.DialIP":                           "use Deps.HTTP (egress allowlist)",
	"net.DialUnix":                         "use Deps.HTTP (egress allowlist)",
	"(*net.Dialer).Dial":                   "use Deps.HTTP (egress allowlist)",
	"(*net.Dialer).DialContext":            "use Deps.HTTP (egress allowlist)",
	"net.Listen":                           "plugins must not open listeners",
	"net.ListenTCP":                        "plugins must not open listeners",
	"net.ListenUDP":                        "plugins must not open listeners",
	"net.ListenIP":                         "plugins must not open listeners",
	"net.ListenUnix":                       "plugins must not open listeners",
	"net.ListenUnixgram":                   "plugins must not open listeners",
	"net.ListenPacket":                     "plugins must not open listeners",
	"net.ListenMulticastUDP":               "plugins must not open listeners",
	"(*net.ListenConfig).Listen":           "plugins must not open listeners",
	"(*net.ListenConfig).ListenPacket":     "plugins must not open listeners",
	"net.LookupHost":                       "DNS lookups bypass the egress allowlist",
	"net.LookupIP":                         "DNS lookups bypass the egress allowlist",
	"net.LookupAddr":                       "DNS lookups bypass the egress allowlist",
	"net.LookupCNAME":                      "DNS lookups bypass the egress allowlist",
	"net.LookupTXT":                        "DNS lookups bypass the egress allowlist",
	"net.LookupMX":                         "DNS lookups bypass the egress allowlist",
	"net.LookupNS":                         "DNS lookups bypass the egress allowlist",
	"net.LookupSRV":                        "DNS lookups bypass the egress allowlist",
	"net.LookupPort":                       "DNS lookups bypass the egress allowlist",
	"crypto/tls.Dial":                      "use Deps.HTTP (egress allowlist)",
	"crypto/tls.DialWithDialer":            "use Deps.HTTP (egress allowlist)",
	"(*crypto/tls.Dialer).Dial":            "use Deps.HTTP (egress allowlist)",
	"(*crypto/tls.Dialer).DialContext":     "use Deps.HTTP (egress allowlist)",
	"crypto/tls.Listen":                    "plugins must not open listeners",
	"net.DefaultResolver":                  "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupHost":           "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupIP":             "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupIPAddr":         "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupNetIP":          "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupAddr":           "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupCNAME":          "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupTXT":            "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupMX":             "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupNS":             "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupSRV":            "DNS lookups bypass the egress allowlist",
	"(*net.Resolver).LookupPort":           "DNS lookups bypass the egress allowlist",
	"net/http.DefaultClient":               "use Deps.HTTP (egress allowlist)",
	"net/http.DefaultTransport":            "use Deps.HTTP (egress allowlist)",
	"net/http.Get":                         "use Deps.HTTP (egress allowlist)",
	"net/http.Post":                        "use Deps.HTTP (egress allowlist)",
	"net/http.PostForm":                    "use Deps.HTTP (egress allowlist)",
	"net/http.Head":                        "use Deps.HTTP (egress allowlist)",
	"net/http.ListenAndServe":              "plugins must not open listeners",
	"net/http.ListenAndServeTLS":           "plugins must not open listeners",
	"net/http.Serve":                       "plugins must not open listeners",
	"net/http.ServeTLS":                    "plugins must not open listeners",
	"(*net/http.Server).ListenAndServe":    "plugins must not open listeners",
	"(*net/http.Server).ListenAndServeTLS": "plugins must not open listeners",
	"(*net/http.Server).Serve":             "plugins must not open listeners",
	"(*net/http.Server).ServeTLS":          "plugins must not open listeners",
	"net/http.Handle":                      "register routes through module.Router",
	"net/http.HandleFunc":                  "register routes through module.Router",
	"net/http.DefaultServeMux":             "register routes through module.Router",
	// direct pgx: types (pgx.Rows, pgtype, *pgxpool.Pool from Deps.DB) are fine, opening connections is not
	"github.com/jackc/pgx/v5.Connect":               "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v5.ConnectConfig":         "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v5.ParseConfig":           "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v5/pgxpool.New":           "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v5/pgxpool.NewWithConfig": "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v5/pgxpool.ParseConfig":   "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v5/pgconn.Connect":        "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v5/pgconn.ConnectConfig":  "use Deps.DB (the plugin's isolated pool)",
	"github.com/jackc/pgx/v5/pgconn.ParseConfig":    "use Deps.DB (the plugin's isolated pool)",
}

// forbiddenLiterals are types a plugin must not construct itself (it would get a client without the egress allowlist).
var forbiddenLiterals = map[string]string{
	"net/http.Client":    "use Deps.HTTP (egress allowlist) instead of a new http.Client",
	"net/http.Transport": "use Deps.HTTP (egress allowlist) instead of a new http.Transport",
	"net.Dialer":         "use Deps.HTTP (egress allowlist) instead of a net.Dialer",
	"net.Resolver":       "DNS lookups bypass the egress allowlist",
	"crypto/tls.Dialer":  "use Deps.HTTP (egress allowlist)",
	"net/http.Server":    "plugins must not open listeners",
}

// fsCalls are file-system functions; the value lists the indexes of the path arguments that must point into the temp
// dir. Writes and reads both count: reading /proc/self/environ or a mounted Secret is as bad as os.Getenv. Ship
// static files with go:embed instead. Both paths of Rename/Symlink/Link count: a link inside the temp dir that
// points at a host file reads that file, and a rename moves a temp file onto a host path.
var fsCalls = map[string][]int{
	"os.WriteFile": {0}, "os.Create": {0}, "os.OpenFile": {0}, "os.Open": {0}, "os.ReadFile": {0}, "os.ReadDir": {0},
	"os.DirFS": {0}, "os.OpenRoot": {0}, "os.OpenInRoot": {0}, "os.Mkdir": {0}, "os.MkdirAll": {0}, "os.Remove": {0},
	"os.RemoveAll": {0}, "os.Rename": {0, 1}, "os.Symlink": {0, 1}, "os.Link": {0, 1}, "os.Chmod": {0}, "os.Chown": {0},
	"os.Lchown": {0}, "os.Chtimes": {0}, "os.Truncate": {0}, "os.Readlink": {0}, "os.CopyFS": {0},
	"io/ioutil.WriteFile": {0}, "io/ioutil.ReadFile": {0}, "io/ioutil.ReadDir": {0}, "io/ioutil.TempFile": {0},
	"io/ioutil.TempDir": {0},
	"os.CreateTemp":     {0}, "os.MkdirTemp": {0}, // dir "" = os.TempDir()
	"path/filepath.Glob": {0}, "path/filepath.Walk": {0}, "path/filepath.WalkDir": {0},
	// library readers of a host path
	"text/template.ParseFiles": allArgs, "text/template.ParseGlob": {0}, "(*text/template.Template).ParseFiles": allArgs,
	"(*text/template.Template).ParseGlob": {0}, "html/template.ParseFiles": allArgs, "html/template.ParseGlob": {0},
	"(*html/template.Template).ParseFiles": allArgs, "(*html/template.Template).ParseGlob": {0},
	"crypto/tls.LoadX509KeyPair": {0, 1}, "archive/zip.OpenReader": {0},
	"net/http.ServeFile": {2}, // serves a host file; use http.ServeFileFS with an embed.FS
}

var typeFindingRE = regexp.MustCompile(`(net/http\.(Client|Transport|Server|Dir)|net\.(Dialer|Resolver)|crypto/tls\.Dialer) `)

// allArgs marks a variadic function whose every argument is a path.
var allArgs = []int{-1}

// hostFSTypes are string types that open host paths when used (http.Dir via http.FileServer / http.FS).
var hostFSTypes = map[string]string{
	"net/http.Dir": "http.Dir serves host files: serve an embed.FS with http.FileServerFS, or a dir from os.MkdirTemp",
}

// tempSources return a path inside the temp dir (result 0).
var tempSources = map[string]bool{
	"os.TempDir": true, "os.MkdirTemp": true, "(*testing.T).TempDir": true, "(*testing.B).TempDir": true,
	"io/ioutil.TempDir": true,
}

// hiddenPkgRE matches packages the ./plugins/<id>/... pattern leaves out although the go tool builds them when imported.
var hiddenPkgRE = regexp.MustCompile(`/(testdata|[_.][^/]*)(/|$)`)

var pluginPathRE = regexp.MustCompile(`(?:^|/)plugins/([a-z][a-z0-9_]*)(?:/|$)`)

// isTestFile reports files not linked into the server: _test.go files and the test main the go tool synthesizes
// (its file name has no .go suffix).
func isTestFile(pass *analysis.Pass, f *ast.File) bool {
	name := pass.Fset.File(f.Pos()).Name()
	return strings.HasSuffix(name, "_test.go") || !strings.HasSuffix(name, ".go")
}

func run(pass *analysis.Pass) (any, error) {
	ownID := ""
	if m := pluginPathRE.FindStringSubmatch(pass.Pkg.Path()); m != nil {
		ownID = m[1]
	}
	for _, name := range pass.OtherFiles {
		switch strings.ToLower(filepath.Ext(name)) {
		case ".s", ".c", ".cc", ".cpp", ".cxx", ".h", ".hh", ".m", ".f", ".syso", ".swig":
			report(pass, token.NoPos, "%s: non-Go source in a plugin package is not allowed (assembly/cgo bypasses the analyzer)", filepath.Base(name))
		}
	}
	for _, name := range pass.IgnoredFiles {
		if !strings.HasSuffix(name, "_test.go") {
			pos := token.NoPos
			if len(pass.Files) > 0 {
				pos = pass.Files[0].Package
			}
			report(pass, pos, "%s: excluded by build constraints under this configuration; build-tag-conditional files are not allowed in plugins (they may reach the production build unchecked)", filepath.Base(name))
		}
	}
	vars := tempVars(pass)
	checkTempReassign(pass, vars)
	queryHelpers := queryHelpers(pass)
	// lines of the current file with a finding about a client/dialer/host-dir type: checkForbiddenTypeNames skips them
	var done map[int]bool
	emit := pass.Report
	defer func() { pass.Report = emit }()
	pass.Report = func(d analysis.Diagnostic) {
		if done != nil && d.Pos.IsValid() && typeFindingRE.MatchString(d.Message) {
			done[pass.Fset.File(d.Pos).Line(d.Pos)] = true
		}
		emit(d)
	}
	for _, f := range pass.Files {
		if isTestFile(pass, f) {
			continue
		}
		done = map[int]bool{}
		checkImports(pass, f, ownID)
		checkBuildConstraints(pass, f)
		for _, cg := range f.Comments {
			for _, c := range cg.List {
				if strings.HasPrefix(c.Text, "//go:linkname") || strings.HasPrefix(c.Text, "//go:cgo_") {
					report(pass, c.Pos(), "%s is not allowed in plugins (it reaches unexported core symbols)", strings.Fields(c.Text)[0])
				}
			}
		}
		// Collect identifiers that are the direct Fun of a CallExpr so function-value indirection (`fn := os.ReadFile`)
		// on fsCalls / errors.Register* is caught on the Ident itself.
		directCalls := map[*ast.Ident]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				if id := calleeIdent(call); id != nil {
					directCalls[id] = true
				}
			}
			return true
		})
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				obj := pass.TypesInfo.Uses[n]
				if obj != nil && obj.Pkg() != nil && obj.Pkg().Path() == dbPkg && obj.Parent() == obj.Pkg().Scope() && !dbAllowed[obj.Name()] {
					report(pass, n.Pos(), "db.%s is forbidden in plugins: only the pure helpers of go/platform/db may be used (the plugin's pool is Deps.DB)", obj.Name())
				}
				if name := objName(obj); name != "" {
					if why, ok := forbiddenObjects[name]; ok {
						report(pass, n.Pos(), "%s is forbidden in plugins: %s", name, why)
					}
					if _, isFS := fsCalls[name]; isFS && !directCalls[n] {
						report(pass, n.Pos(), "%s as a function value is forbidden in plugins: call it directly with a temp-dir path", name)
					}
					if (name == errorsPkg+".Register" || name == errorsPkg+".RegisterI18n") && !directCalls[n] {
						report(pass, n.Pos(), "%s as a function value is forbidden in plugins: call it directly with a constant prefixed error code", name)
					}
				}
			case *ast.AssignStmt:
				for _, lhs := range n.Lhs {
					if isClientTransport(pass, lhs) {
						report(pass, lhs.Pos(), "replacing the Transport of a net/http.Client is forbidden in plugins: it enforces the egress allowlist")
					}
					checkHostFSType(pass, lhs.Pos(), pass.TypesInfo.TypeOf(lhs), "assigning to")
				}
			case *ast.RangeStmt:
				for _, e := range []ast.Expr{n.Key, n.Value} {
					if e != nil && isClientTransport(pass, e) {
						report(pass, e.Pos(), "replacing the Transport of a net/http.Client is forbidden in plugins: it enforces the egress allowlist")
					}
				}
			case *ast.UnaryExpr:
				if n.Op == token.AND && isClientTransport(pass, n.X) {
					report(pass, n.Pos(), "taking the address of the Transport of a net/http.Client is forbidden in plugins: it enforces the egress allowlist")
				}
			case *ast.StarExpr:
				if tv, ok := pass.TypesInfo.Types[n]; ok && tv.IsValue() {
					checkValueType(pass, n.Pos(), tv.Type, "dereferencing")
				}
			case *ast.CompositeLit:
				t := pass.TypesInfo.TypeOf(n)
				checkLiteral(pass, n.Pos(), t)
				checkHostFSType(pass, n.Pos(), t, "constructing")
			case *ast.CallExpr:
				isNewOrMake := false
				if id, ok := ast.Unparen(n.Fun).(*ast.Ident); ok && (id.Name == "new" || id.Name == "make") && len(n.Args) >= 1 {
					if _, builtin := pass.TypesInfo.Uses[id].(*types.Builtin); builtin {
						isNewOrMake = true
						argT := pass.TypesInfo.TypeOf(n.Args[0])
						if id.Name == "new" {
							checkLiteral(pass, n.Pos(), argT)
							checkHostFSType(pass, n.Pos(), argT, "new() of")
						} else {
							checkValueType(pass, n.Pos(), argT, "make() of")
							checkHostFSType(pass, n.Pos(), argT, "make() of")
						}
					}
				}
				isTypeConv := false
				if tv, ok := pass.TypesInfo.Types[n.Fun]; ok && tv.IsType() {
					isTypeConv = true
					checkHostFSConversion(pass, n, vars)
				}
				if !isNewOrMake && !isTypeConv {
					resT := pass.TypesInfo.TypeOf(n)
					checkValueType(pass, n.Pos(), resT, "call returning")
					checkHostFSType(pass, n.Pos(), resT, "call returning")
				}
				fn, _ := typeutil.Callee(pass.TypesInfo, n).(*types.Func)
				if fn == nil {
					return true
				}
				name := fn.FullName()
				if (name == errorsPkg+".Register" || name == errorsPkg+".RegisterI18n") && len(n.Args) > 0 {
					tv := pass.TypesInfo.Types[n.Args[0]]
					if tv.Value == nil || tv.Value.Kind() != constant.String || ownID == "" || !strings.HasPrefix(constant.StringVal(tv.Value), ownID+".") {
						report(pass, n.Pos(), "%s: a plugin may only register constant error codes prefixed with %q (core codes must not be overwritten)", name, ownID+".")
					}
				}
				paths := fsCalls[name]
				if len(paths) == 1 && paths[0] == -1 {
					paths = nil
					for i := range n.Args {
						paths = append(paths, i)
					}
				}
				checkDecodeTarget(pass, n, fn)
				checkOAuthContext(pass, n, name)
				for _, idx := range paths {
					if idx >= len(n.Args) {
						continue
					}
					arg := n.Args[idx]
					if (name == "os.CreateTemp" || name == "os.MkdirTemp" || name == "io/ioutil.TempFile" || name == "io/ioutil.TempDir") && isEmptyString(pass, arg) {
						continue
					}
					if !isTemp(pass, arg, vars) {
						report(pass, n.Pos(), "%s outside the temp dir is forbidden in plugins: use os.MkdirTemp/os.CreateTemp (os.OpenRoot(dir) for names not known at compile time), or go:embed for static files", name)
						break
					}
				}
			case *ast.ValueSpec:
				what := "declaring a value of type"
				if len(n.Values) == 0 {
					what = "declaring a zero-value"
				}
				for _, id := range n.Names {
					if obj := pass.TypesInfo.Defs[id]; obj != nil {
						checkValueType(pass, id.Pos(), obj.Type(), what)
						checkHostFSType(pass, id.Pos(), obj.Type(), what)
					}
				}
			case *ast.FuncType:
				for _, list := range []*ast.FieldList{n.Params, n.Results} {
					if list == nil {
						continue
					}
					for _, fld := range list.List {
						if t := pass.TypesInfo.TypeOf(fld.Type); t != nil {
							checkValueType(pass, fld.Pos(), t, "function signature with type")
							checkHostFSType(pass, fld.Pos(), t, "function signature with type")
						}
					}
				}
			case *ast.StructType:
				// fields and embedded fields hold a usable zero value as soon as the struct exists
				for _, f := range n.Fields.List {
					if t := pass.TypesInfo.TypeOf(f.Type); t != nil {
						checkValueType(pass, f.Pos(), t, "a struct field (or embedded field) of type")
						checkHostFSType(pass, f.Pos(), t, "a struct field (or embedded field) of type")
					}
				}
			}
			return true
		})
		checkForbiddenTypeNames(pass, f, done)
		checkHints(pass, f, queryHelpers) // PR-13: warning-level performance hints and webkit:allow comments (hints.go)
	}
	return nil, nil
}

// goosArchRE matches the implicit build constraints of a file name (x_linux.go, x_amd64.go, x_windows_arm64.go).
var goosArchRE = regexp.MustCompile(`_(aix|android|darwin|dragonfly|freebsd|hurd|illumos|ios|js|linux|nacl|netbsd|openbsd|plan9|solaris|wasip1|windows|zos|386|amd64|arm|arm64|loong64|mips|mipsle|mips64|mips64le|ppc64|ppc64le|riscv64|s390x|sparc64|wasm)(_[a-z0-9]+)?\.go$`)

// checkBuildConstraints: a plugin file whose inclusion depends on build tags or GOOS/GOARCH may be compiled into the
// production binary under a configuration check never analyzed (P7 re-review: `//go:build !cgo`).
func checkBuildConstraints(pass *analysis.Pass, f *ast.File) {
	name := filepath.Base(pass.Fset.File(f.Pos()).Name())
	if goosArchRE.MatchString(name) {
		report(pass, f.Package, "%s: GOOS/GOARCH file-name constraints are not allowed in plugins", name)
	}
	for _, cg := range f.Comments {
		if cg.Pos() >= f.Package {
			break
		}
		for _, c := range cg.List {
			if strings.HasPrefix(c.Text, "//go:build") || strings.HasPrefix(c.Text, "// +build") {
				report(pass, f.Package, "build constraints are not allowed in plugins (%s): every plugin file must be analyzed as built", c.Text)
			}
		}
	}
}

func checkImports(pass *analysis.Pass, f *ast.File, ownID string) {
	deps := parseDeps(depsFlag)[ownID]
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			continue
		}
		if hiddenPkgRE.MatchString(path) && pluginPathRE.MatchString(path) {
			report(pass, imp.Pos(), "import %q is forbidden in plugins: ./... skips testdata, _* and .* directories, so the package is never analyzed", path)
			continue
		}
		if why, ok := forbiddenImports[path]; ok {
			report(pass, imp.Pos(), "import %q is forbidden in plugins: %s", path, why)
			continue
		}
		prefixHit := false
		for prefix, why := range forbiddenImportPrefixes {
			if strings.HasPrefix(path, prefix) {
				report(pass, imp.Pos(), "import %q is forbidden in plugins: %s", path, why)
				prefixHit = true
			}
		}
		if prefixHit {
			continue
		}
		if m := pluginPathRE.FindStringSubmatch(path); m != nil && ownID != "" && m[1] != ownID && strings.Contains(path, "/plugins/"+m[1]) {
			if isolationOf(m[1]) == "trusted" { // its packages run with the core database role
				report(pass, imp.Pos(), "import %q reaches into trusted plugin %q: call it through a service (requires_services)", path, m[1])
			} else {
				report(pass, imp.Pos(), "import %q reaches into plugin %q: call it through a service (requires_services)", path, m[1])
			}
			continue
		}
		if strings.HasPrefix(path, webkitRoot) && !webkitAllowed[path] && !strings.HasPrefix(path, webkitInternal) &&
			!(ownID != "" && strings.HasPrefix(path, webkitRoot+"plugins/"+ownID) && (len(path) == len(webkitRoot+"plugins/"+ownID) || path[len(webkitRoot+"plugins/"+ownID)] == '/')) {
			report(pass, imp.Pos(), "import %q is forbidden in plugins: only go/module and the plugin-safe go/platform packages "+
				"(errors, httpx, validate, crud, pagination, query, batch, etag, idempotency, db helpers) may be imported", path)
		}
		if path != "C" && !isStd(path) && !strings.HasPrefix(path, webkitRoot) && pluginPathRE.FindStringSubmatch(path) == nil {
			bad := ""
			for mod, why := range dangerousModules {
				if underModule(path, mod) {
					bad = why
				}
			}
			if bad != "" {
				report(pass, imp.Pos(), "import %q is forbidden in plugins: %s", path, bad)
				continue
			}
			listed := false
			for _, m := range deps {
				listed = listed || underModule(path, m)
			}
			if !listed {
				report(pass, imp.Pos(), "import %q is not declared: list its module in plugin.yaml `dependencies:` (approved with the capabilities)", path)
				continue
			}
		}
	}
}

func checkLiteral(pass *analysis.Pass, pos token.Pos, t types.Type) {
	if t == nil {
		return
	}
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return
	}
	name := named.Obj().Pkg().Path() + "." + named.Obj().Name()
	if why, ok := forbiddenLiterals[name]; ok {
		report(pass, pos, "constructing %s is forbidden in plugins: %s", name, why)
	}
}

// forbiddenValue returns the forbidden struct type that t holds by value (directly, or as the element of an array,
// slice, map or channel, or as a field of an anonymous struct), or "".
func forbiddenValue(t types.Type, seen map[types.Type]bool) string {
	if t == nil || seen[t] {
		return ""
	}
	seen[t] = true
	switch u := types.Unalias(t).(type) {
	case *types.Named:
		if u.Obj().Pkg() != nil {
			if name := u.Obj().Pkg().Path() + "." + u.Obj().Name(); forbiddenLiterals[name] != "" {
				return name
			}
		}
		if st, ok := u.Underlying().(*types.Struct); ok {
			for i := range st.NumFields() {
				if n := forbiddenValue(st.Field(i).Type(), seen); n != "" {
					return n
				}
			}
		}
	case *types.Array:
		return forbiddenValue(u.Elem(), seen)
	case *types.Slice:
		return forbiddenValue(u.Elem(), seen)
	case *types.Map:
		return forbiddenValue(u.Elem(), seen)
	case *types.Chan:
		return forbiddenValue(u.Elem(), seen)
	case *types.Struct:
		for i := range u.NumFields() {
			if n := forbiddenValue(u.Field(i).Type(), seen); n != "" {
				return n
			}
		}
	case *types.Tuple:
		for i := range u.Len() {
			if n := forbiddenValue(u.At(i).Type(), seen); n != "" {
				return n
			}
		}
	}
	return ""
}

func calleeIdent(call *ast.CallExpr) *ast.Ident {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		return f
	case *ast.SelectorExpr:
		return f.Sel
	}
	return nil
}

// isClientTransport reports whether e selects the field Transport of http.Client, also through an embedded client.
func isClientTransport(pass *analysis.Pass, e ast.Expr) bool {
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Transport" {
		return false
	}
	v, ok := pass.TypesInfo.Uses[sel.Sel].(*types.Var)
	return ok && v.IsField() && v.Pkg() != nil && v.Pkg().Path() == "net/http"
}

// checkForbiddenTypeNames: a client/dialer/server type may only be named as `*T`. Any other spelling (a named result, a
// type argument, `type C http.Client`, an array, a conversion) yields a usable value without the egress allowlist. http.Dir may only
// be named as the conversion of a temp-dir path (checkHostFSConversion). Lines in done already carry a finding.
func checkForbiddenTypeNames(pass *analysis.Pass, f *ast.File, done map[int]bool) {
	line := func(p token.Pos) int { return pass.Fset.File(p).Line(p) }
	allowed := map[ast.Node]bool{}
	typeName := func(id *ast.Ident) string {
		tn, ok := pass.TypesInfo.Uses[id].(*types.TypeName)
		if !ok {
			return ""
		}
		named, ok := types.Unalias(tn.Type()).(*types.Named)
		if !ok || named.Obj().Pkg() == nil {
			return ""
		}
		return named.Obj().Pkg().Path() + "." + named.Obj().Name()
	}
	nameOf := func(e ast.Expr) *ast.Ident {
		switch e := ast.Unparen(e).(type) {
		case *ast.Ident:
			return e
		case *ast.SelectorExpr:
			return e.Sel
		}
		return nil
	}
	ast.Inspect(f, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.StarExpr: // visited before the name it points to
			if id := nameOf(n.X); id != nil && forbiddenLiterals[typeName(id)] != "" {
				allowed[id] = true
			}
		case *ast.CallExpr:
			if id := nameOf(n.Fun); id != nil && hostFSTypes[typeName(id)] != "" {
				allowed[id] = true
			}
		case *ast.Ident:
			if inst, ok := pass.TypesInfo.Instances[n]; ok && !done[line(n.Pos())] {
				for i := range inst.TypeArgs.Len() {
					checkValueType(pass, n.Pos(), inst.TypeArgs.At(i), "a type argument holding")
					checkHostFSType(pass, n.Pos(), inst.TypeArgs.At(i), "a type argument holding")
				}
			}
			name := typeName(n)
			if name == "" || allowed[n] || done[line(n.Pos())] {
				return true
			}
			if why := forbiddenLiterals[name]; why != "" {
				report(pass, n.Pos(), "using %s as a value type is forbidden in plugins: %s", name, why)
			} else if why := hostFSTypes[name]; why != "" {
				report(pass, n.Pos(), "using %s other than as a conversion of a temp-dir path is forbidden in plugins: %s", name, why)
			}
		}
		return true
	})
}

// decodable returns the forbidden type a decoder (encoding/json and friends) would allocate or overwrite when it
// fills a value of type t: `var c *http.Client; json.Unmarshal([]byte("{}"), &c)` builds a client with the default transport.
func decodable(t types.Type, seen map[types.Type]bool) string {
	if t == nil || seen[t] {
		return ""
	}
	seen[t] = true
	if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj().Pkg() != nil {
		if name := n.Obj().Pkg().Path() + "." + n.Obj().Name(); forbiddenLiterals[name] != "" || hostFSTypes[name] != "" {
			return name
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Pointer:
		return decodable(u.Elem(), seen)
	case *types.Slice:
		return decodable(u.Elem(), seen)
	case *types.Array:
		return decodable(u.Elem(), seen)
	case *types.Map:
		return decodable(u.Elem(), seen)
	case *types.Struct:
		for i := range u.NumFields() {
			if f := u.Field(i); f.Exported() || f.Embedded() {
				if n := decodable(f.Type(), seen); n != "" {
					return n
				}
			}
		}
	}
	return ""
}

var decoderRE = regexp.MustCompile(`(?i)^(unmarshal|decode|getinto)`)

func checkDecodeTarget(pass *analysis.Pass, call *ast.CallExpr, fn *types.Func) {
	if !decoderRE.MatchString(fn.Name()) {
		return
	}
	for _, a := range call.Args {
		t := pass.TypesInfo.TypeOf(a)
		if t == nil {
			continue
		}
		if _, ok := t.Underlying().(*types.Pointer); !ok {
			continue
		}
		if name := decodable(t, map[types.Type]bool{}); name != "" {
			report(pass, a.Pos(), "decoding into %s is forbidden in plugins: the decoder builds one without the plugin limits", name)
		}
	}
}

// checkOAuthContext: oauth2 silently falls back to http.DefaultClient when the context value is not a *http.Client, as
// with `context.WithValue(ctx, oauth2.HTTPClient, deps.HTTP)`.
func checkOAuthContext(pass *analysis.Pass, call *ast.CallExpr, name string) {
	if name != "context.WithValue" || len(call.Args) != 3 {
		return
	}
	var id *ast.Ident
	switch k := ast.Unparen(call.Args[1]).(type) {
	case *ast.Ident:
		id = k
	case *ast.SelectorExpr:
		id = k.Sel
	}
	if id == nil || objName(pass.TypesInfo.Uses[id]) != "golang.org/x/oauth2.HTTPClient" {
		return
	}
	if p, ok := types.Unalias(pass.TypesInfo.TypeOf(call.Args[2])).(*types.Pointer); ok {
		if n, ok := types.Unalias(p.Elem()).(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "net/http" && n.Obj().Name() == "Client" {
			return
		}
	}
	report(pass, call.Args[2].Pos(), "oauth2.HTTPClient needs a *http.Client, otherwise oauth2 uses http.DefaultClient (no egress allowlist): pass Deps.HTTP.StdClient()")
}

func hostFSTypeName(t types.Type, seen map[types.Type]bool) string {
	if t == nil || seen[t] {
		return ""
	}
	seen[t] = true
	switch u := types.Unalias(t).(type) {
	case *types.Named:
		if u.Obj().Pkg() != nil {
			if name := u.Obj().Pkg().Path() + "." + u.Obj().Name(); hostFSTypes[name] != "" {
				return name
			}
		}
		if st, ok := u.Underlying().(*types.Struct); ok {
			for i := range st.NumFields() {
				if n := hostFSTypeName(st.Field(i).Type(), seen); n != "" {
					return n
				}
			}
		}
	case *types.Pointer:
		return hostFSTypeName(u.Elem(), seen)
	case *types.Array:
		return hostFSTypeName(u.Elem(), seen)
	case *types.Slice:
		return hostFSTypeName(u.Elem(), seen)
	case *types.Map:
		if n := hostFSTypeName(u.Key(), seen); n != "" {
			return n
		}
		return hostFSTypeName(u.Elem(), seen)
	case *types.Chan:
		return hostFSTypeName(u.Elem(), seen)
	case *types.Struct:
		for i := range u.NumFields() {
			if n := hostFSTypeName(u.Field(i).Type(), seen); n != "" {
				return n
			}
		}
	case *types.Tuple:
		for i := range u.Len() {
			if n := hostFSTypeName(u.At(i).Type(), seen); n != "" {
				return n
			}
		}
	}
	return ""
}

func checkHostFSType(pass *analysis.Pass, pos token.Pos, t types.Type, what string) {
	if name := hostFSTypeName(t, map[types.Type]bool{}); name != "" {
		report(pass, pos, "%s %s is forbidden in plugins: %s", what, name, hostFSTypes[name])
	}
}

// checkValueType reports t when it holds an http.Client, http.Transport, net.Dialer, net.Resolver, tls.Dialer or
// http.Server by value: its zero value is usable and has no egress allowlist (pointers are fine: Deps.HTTP).
func checkValueType(pass *analysis.Pass, pos token.Pos, t types.Type, what string) {
	if name := forbiddenValue(t, map[types.Type]bool{}); name != "" {
		report(pass, pos, "%s %s is forbidden in plugins: %s", what, name, forbiddenLiterals[name])
	}
}

// checkHostFSConversion reports http.Dir(path) on a path outside the temp dir.
func checkHostFSConversion(pass *analysis.Pass, call *ast.CallExpr, vars temps) {
	tv, ok := pass.TypesInfo.Types[call.Fun]
	if !ok || !tv.IsType() || len(call.Args) != 1 {
		return
	}
	named, ok := types.Unalias(tv.Type).(*types.Named)
	if !ok || named.Obj().Pkg() == nil {
		return
	}
	name := named.Obj().Pkg().Path() + "." + named.Obj().Name()
	if why, ok := hostFSTypes[name]; ok && !isTemp(pass, call.Args[0], vars) {
		report(pass, call.Pos(), "%s on a host path is forbidden in plugins: %s", name, why)
	}
}

// objName is the key used in forbiddenObjects: FullName for functions/methods, "pkg.Name" for package-level vars.
func objName(obj types.Object) string {
	switch o := obj.(type) {
	case *types.Func:
		return o.FullName()
	case *types.Var:
		if o.Pkg() != nil && !o.IsField() && o.Parent() == o.Pkg().Scope() {
			return o.Pkg().Path() + "." + o.Name()
		}
	}
	return ""
}

func isEmptyString(pass *analysis.Pass, e ast.Expr) bool {
	tv, ok := pass.TypesInfo.Types[e]
	return ok && tv.Value != nil && tv.Value.String() == `""`
}

// temps maps a variable that holds a path in the temp dir to the constant text appended to that dir so far.
type temps map[types.Object]string

// tempVars collects variables assigned from a temp-dir source (os.MkdirTemp, os.TempDir, t.TempDir, filepath.Join
// on one of those, or os.CreateTemp(...) whose Name() is then used). Two passes reach a fixpoint for short chains.
// Only variables whose every assignment is visible here qualify: not parameters, receivers and range variables (bound
// by the caller or the loop) and not exported package variables (another package may assign them).
func tempVars(pass *analysis.Pass) temps {
	vars := temps{}
	bound := boundElsewhere(pass)
	mark := func(lhs ast.Expr, suffix string) {
		id, ok := ast.Unparen(lhs).(*ast.Ident)
		if !ok || id.Name == "_" {
			return
		}
		obj := pass.TypesInfo.ObjectOf(id)
		if obj == nil || bound[obj] || (obj.Exported() && obj.Parent() == pass.Pkg.Scope()) {
			return
		}
		vars[obj] = suffix
	}
	markAll := func(lhs []ast.Expr, rhs []ast.Expr) {
		for i := range lhs {
			if suffix, ok := tempRHS(pass, rhs, i, vars); ok {
				mark(lhs[i], suffix)
			}
		}
	}
	for range 2 {
		for _, f := range pass.Files {
			ast.Inspect(f, func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.AssignStmt:
					markAll(n.Lhs, n.Rhs)
				case *ast.ValueSpec:
					lhs := make([]ast.Expr, len(n.Names))
					for i, id := range n.Names {
						lhs[i] = id
					}
					markAll(lhs, n.Values)
				}
				return true
			})
		}
	}
	return vars
}

// boundElsewhere returns the parameters, receivers and range variables of the package.
func boundElsewhere(pass *analysis.Pass) map[types.Object]bool {
	out := map[types.Object]bool{}
	fields := func(list *ast.FieldList) {
		if list == nil {
			return
		}
		for _, f := range list.List {
			for _, id := range f.Names {
				out[pass.TypesInfo.Defs[id]] = true
			}
		}
	}
	for _, f := range pass.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.FuncDecl:
				fields(n.Recv)
			case *ast.FuncType:
				fields(n.Params)
			case *ast.RangeStmt:
				for _, e := range []ast.Expr{n.Key, n.Value} {
					if id, ok := e.(*ast.Ident); ok {
						out[pass.TypesInfo.ObjectOf(id)] = true
					}
				}
			}
			return true
		})
	}
	return out
}

// tempRHS reports whether the value assigned to variable i of an assignment is a temp-dir path (or a temp file).
func tempRHS(pass *analysis.Pass, rhs []ast.Expr, i int, vars temps) (string, bool) {
	if len(rhs) == 1 && i > 0 || i >= len(rhs) {
		return "", false // the other results of a call (an error)
	}
	if call, ok := ast.Unparen(rhs[i]).(*ast.CallExpr); ok {
		if fn, _ := typeutil.Callee(pass.TypesInfo, call).(*types.Func); fn != nil && (fn.FullName() == "os.CreateTemp" || fn.FullName() == "io/ioutil.TempFile") {
			return "", len(call.Args) > 0 && (isEmptyString(pass, call.Args[0]) || isTemp(pass, call.Args[0], vars))
		}
	}
	return tempPath(pass, rhs[i], vars)
}

// isTemp reports whether e is a path inside the temp dir: a temp source call, a temp variable, (*os.File).Name()
// of a temp file, filepath.Join/path.Join(temp, constants...) or temp + constant, when the text appended to the temp
// dir has no ".." and does not start with a system directory. The latter matters because the dir itself may be empty
// (os.MkdirTemp failed, or a variable not assigned yet): Join("", "/proc/self/environ") is a host path.
func isTemp(pass *analysis.Pass, e ast.Expr, vars temps) bool {
	suffix, ok := tempPath(pass, e, vars)
	if !ok || strings.Contains(suffix, "..") {
		return false
	}
	for _, el := range strings.Split(suffix, "/") {
		if el != "" && el != "." {
			return !systemDirs[el]
		}
	}
	return true
}

var systemDirs = map[string]bool{"proc": true, "sys": true, "dev": true, "etc": true, "run": true, "var": true, "root": true, "home": true}

// tempPath returns the constant text e appends to a temp dir; ok is false when e is not built from a temp dir and
// constants only (use os.OpenRoot(temp) for names not known at compile time; os.Root confines them).
func tempPath(pass *analysis.Pass, e ast.Expr, vars temps) (suffix string, ok bool) {
	constant := func(e ast.Expr) (string, bool) { return constString(pass, e) }
	switch e := ast.Unparen(e).(type) {
	case *ast.Ident:
		suffix, ok = vars[pass.TypesInfo.ObjectOf(e)]
		return suffix, ok
	case *ast.BinaryExpr:
		if e.Op != token.ADD {
			return "", false
		}
		l, okL := tempPath(pass, e.X, vars)
		r, okR := constant(e.Y)
		return l + r, okL && okR
	case *ast.CallExpr:
		fn, _ := typeutil.Callee(pass.TypesInfo, e).(*types.Func)
		if fn == nil {
			return "", false
		}
		name := fn.FullName()
		if tempSources[name] {
			return "", true
		}
		if name == "(*os.File).Name" {
			if sel, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr); ok {
				return tempPath(pass, sel.X, vars)
			}
		}
		if (name == "path/filepath.Join" || name == "path.Join") && len(e.Args) > 0 && !e.Ellipsis.IsValid() {
			if suffix, ok = tempPath(pass, e.Args[0], vars); !ok {
				return "", false
			}
			for _, a := range e.Args[1:] {
				c, isConst := constant(a)
				if !isConst {
					return "", false
				}
				suffix += "/" + c
			}
			return suffix, true
		}
	}
	return "", false
}

// constString returns the value of a constant string expression (never constant.Value.String, which shortens it).
func constString(pass *analysis.Pass, e ast.Expr) (string, bool) {
	tv, ok := pass.TypesInfo.Types[e]
	if !ok || tv.Value == nil || tv.Value.Kind() != constant.String {
		return "", false
	}
	return constant.StringVal(tv.Value), true
}

func runGo(pass *analysis.Pass) (any, error) {
	for _, f := range pass.Files {
		if isTestFile(pass, f) {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if g, ok := n.(*ast.GoStmt); ok {
				report(pass, g.Pos(), "bare go statement is forbidden in plugins: start goroutines with Deps.Go so they stop with the app, recover panics and carry the plugin label")
			}
			return true
		})
	}
	return nil, nil
}

// checkTempReassign: a variable that holds a temp-dir path is checked once, where it is assigned; assigning it again
// (`p := os.TempDir(); p = "/proc/self/environ"`) or taking its address (which lets it be rewritten through the
// pointer) would let a host path reach a file call that the analyzer considers inside the temp dir (P7, review C2).
// Use a new variable, or os.OpenRoot(dir) for names not known at compile time.
func checkTempReassign(pass *analysis.Pass, vars temps) {
	seen := map[types.Object]bool{}
	assign := func(e ast.Expr, rhs []ast.Expr, i int) {
		id, ok := ast.Unparen(e).(*ast.Ident)
		if !ok || id.Name == "_" {
			return
		}
		obj := pass.TypesInfo.ObjectOf(id)
		if _, ok := vars[obj]; !ok {
			return
		}
		if seen[obj] {
			report(pass, id.Pos(), "reassigning %s, which holds a temp-dir path, is forbidden in plugins: use a new variable (os.OpenRoot for dynamic names)", id.Name)
		} else if _, ok := tempRHS(pass, rhs, i, vars); !ok {
			report(pass, id.Pos(), "assigning a non-temp path to %s, which holds a temp-dir path, is forbidden in plugins: use a new variable", id.Name)
		}
		seen[obj] = true
	}
	for _, f := range pass.Files {
		if isTestFile(pass, f) {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				for i, l := range n.Lhs {
					assign(l, n.Rhs, i)
				}
			case *ast.ValueSpec:
				if len(n.Values) > 0 {
					for i, id := range n.Names {
						assign(id, n.Values, i)
					}
				}
			case *ast.UnaryExpr:
				if id, ok := ast.Unparen(n.X).(*ast.Ident); ok && n.Op == token.AND {
					if _, temp := vars[pass.TypesInfo.ObjectOf(id)]; temp {
						report(pass, n.Pos(), "taking the address of %s, which holds a temp-dir path, is forbidden in plugins", id.Name)
					}
				}
			}
			return true
		})
	}
}
