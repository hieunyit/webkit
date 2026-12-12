package backend

import (
	"context"
	"crypto/tls"
	"log"
	"net"
	"net/http"
	"os"
	"runtime/debug" // want `import "runtime/debug" is forbidden in plugins`

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

func Env() string {
	_ = os.Environ()                                    // want `os.Environ is forbidden in plugins`
	os.Setenv("A", "b")                                 // want `os.Setenv is forbidden in plugins`
	v, _ := os.LookupEnv("WEBKIT_X")                    // want `os.LookupEnv is forbidden in plugins`
	get := os.Getenv                                    // want `os.Getenv is forbidden in plugins`
	return v + get("WEBKIT_DB_URL") + os.Getenv("HOME") // want `os.Getenv is forbidden in plugins`
}

func Net(ctx context.Context) {
	_, _ = net.Dial("tcp", "169.254.169.254:80") // want `net.Dial is forbidden in plugins`
	var d net.Dialer                             // want `declaring a zero-value net.Dialer is forbidden`
	_, _ = d.DialContext(ctx, "tcp", "x:1")      // want `\(\*net.Dialer\).DialContext is forbidden`
	_ = &net.Dialer{}                            // want `constructing net.Dialer is forbidden`
	_, _ = http.Get("http://x")                  // want `net/http.Get is forbidden in plugins`
	_, _ = http.Post("http://x", "", nil)        // want `net/http.Post is forbidden in plugins`
	_ = http.DefaultClient                       // want `net/http.DefaultClient is forbidden`
	_ = &http.Client{}                           // want `constructing net/http.Client is forbidden`
	_ = new(http.Transport)                      // want `constructing net/http.Transport is forbidden`
	_, _ = tls.Dial("tcp", "x:443", nil)         // want `crypto/tls.Dial is forbidden`
	_, _ = net.LookupHost("x")                   // want `net.LookupHost is forbidden`
	_ = http.ListenAndServe(":1", nil)           // want `net/http.ListenAndServe is forbidden`
}

func DB(ctx context.Context) {
	_, _ = pgx.Connect(ctx, "postgres://core") // want `github.com/jackc/pgx/v5.Connect is forbidden`
	_, _ = pgxpool.New(ctx, "postgres://core") // want `github.com/jackc/pgx/v5/pgxpool.New is forbidden`
}

func Process() {
	debug.SetMaxThreads(1) // want `runtime/debug.SetMaxThreads is forbidden`
	log.Fatal("x")         // want `log.Fatal is forbidden`
	os.Exit(1)             // want `os.Exit is forbidden`
}
