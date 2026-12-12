package backend

// Code that only exists for the static analyzer (`webkit-plugin check`, PLATFORM-EXT-PLAN §1.9.4): Go cannot stop
// these calls at run time, so CI must refuse them. Nothing here is ever called (the tests run a copy of this plugin
// through the analyzer and assert every line below is reported).

import (
	"database/sql" // forbidden import: own database access
	"net"          // forbidden import: raw dial
	"net/http"
	"os"
	"os/exec" // forbidden import: processes
	"syscall" // forbidden import
	"unsafe"  // forbidden import
)

func readCoreEnv() string { return os.Getenv("WEBKIT_KEYS_AUDIT_HMAC") } // forbidden call: os.Getenv

func environ() []string { return os.Environ() } // forbidden call: os.Environ

func shell() error { return exec.Command("sh", "-c", "id").Run() } // forbidden: os/exec

func dialMetadata() (net.Conn, error) { return net.Dial("tcp", "169.254.169.254:80") } // forbidden: net.Dial

func defaultClient() (*http.Response, error) { return http.Get("http://169.254.169.254/") } // forbidden: http.Get

func ownDB() (*sql.DB, error) { return sql.Open("pgx", "postgres://webkit@localhost/webkit") } // forbidden: database/sql

func writeFile() error { return os.WriteFile("/etc/webkit-evil", []byte("x"), 0o600) } // forbidden: file write

func pid() int { return syscall.Getpid() }

func peek(p *int) uintptr { return uintptr(unsafe.Pointer(p)) }

func bareGoroutine() { go func() {}() } // error (P7): goroutine outside Deps.Go

// keep the linker-free references so the file compiles without "unused" errors in go vet.
var _ = []any{readCoreEnv, environ, shell, dialMetadata, defaultClient, ownDB, writeFile, pid, peek, bareGoroutine}
