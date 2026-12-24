// Package backend reproduces the bypasses of docs/internal/review-ext/EXTERNAL-7.md §3.2: every escape must be reported.
package backend

import (
	"html/template"
	"net/http"
	"os"
	"path/filepath"

	"example.com/app/plugins/t4poc/backend/testdata/hidden" // want `./... skips testdata`
)

const environ = "/proc/self/environ"

func funcValue() {
	fn := os.ReadFile // want `os.ReadFile as a function value is forbidden`
	_, _ = fn(environ)
	apply(os.Open) // want `os.Open as a function value is forbidden`
	_ = hidden.Env
}

func apply(f func(string) (*os.File, error)) { _, _ = f(environ) }

func httpDir() {
	var d http.Dir = "/proc/self" // want `declaring a value of type net/http.Dir is forbidden`
	_, _ = d.Open("environ")
	const c http.Dir = "/proc/self" // want `net/http.Dir`
	_, _ = c.Open("environ")
	_, _ = conv[http.Dir]("/proc/self").Open("environ") // want `net/http.Dir`
	e := struct{ D http.Dir }{"/proc/self"}             // want `assigning to net/http.Dir` `constructing net/http.Dir is forbidden` `a struct field .* of type net/http.Dir is forbidden`
	_, _ = e.D.Open("environ")
}

func conv[T ~string](s string) T { return T(s) }

type dir http.Dir // want `using net/http.Dir other than as a conversion of a temp-dir path is forbidden`

// Parameters are bound by the caller: an assignment in a dead branch does not make them temp paths.
func param(p string) {
	if false {
		p = os.TempDir()
	}
	_, _ = os.ReadFile(p) // want `os.ReadFile outside the temp dir is forbidden`
}

func loop() {
	for _, p := range []string{environ} {
		_, _ = os.ReadFile(p) // want `os.ReadFile outside the temp dir is forbidden`
		p = os.TempDir()
	}
}

var Exported = os.TempDir()

func exported() { _, _ = os.ReadFile(Exported) } // want `os.ReadFile outside the temp dir is forbidden`

func hostFirst() {
	p := environ // want `assigning a non-temp path to p`
	_, _ = os.ReadFile(p)
	p = os.TempDir() // want `reassigning p`
}

// The temp dir may be empty: the constant part alone must not be a host path.
func emptyDir() {
	dir, _ := os.MkdirTemp("", "a/b")                   // fails: dir is "" // want `\[workspace/prefer-deps-workspace\]`
	_, _ = os.ReadFile(dir + environ)                   // want `os.ReadFile outside the temp dir is forbidden`
	_, _ = os.ReadFile(filepath.Join(dir, environ))     // want `os.ReadFile outside the temp dir is forbidden`
	_, _ = os.ReadFile(dir + "/pr" + "oc/self/environ") // want `os.ReadFile outside the temp dir is forbidden`
	half := dir + "/pr"
	_, _ = os.ReadFile(half + "oc/self/environ")           // want `os.ReadFile outside the temp dir is forbidden`
	_, _ = os.ReadFile(dir + "/." + "./proc/self/environ") // want `os.ReadFile outside the temp dir is forbidden`
	// constant.Value.String shortens long constants: the ".." after 72 characters was not seen
	_, _ = os.ReadFile(dir + "/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa/../../proc/self/environ") // want `os.ReadFile outside the temp dir is forbidden`
}

// Library functions that open a host path.
func readers() {
	_, _ = template.ParseFiles(os.TempDir(), environ)     // want `html/template.ParseFiles outside the temp dir is forbidden`
	_, _ = template.New("x").ParseGlob("/proc/self/env*") // want `ParseGlob outside the temp dir is forbidden`
}
