package apisurface

import (
	"bytes"
	"encoding/json"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"sync"
	"testing"
)

const modulePath = "github.com/hieunyit/webkit/go/"

// loadPublic type-checks the public packages from the compiler's export data (`go list -export`), keyed by their path
// relative to go/. Standard library only. The target is pinned to linux/amd64 without cgo and without build tags, so
// the result does not depend on the machine that runs the test.
var loadPublic = sync.OnceValues(func() (map[string]*types.Package, error) {
	args := []string{"list", "-export", "-deps", "-json=ImportPath,Export"}
	for _, p := range publicPaths() {
		args = append(args, modulePath+p)
	}
	cmd := exec.Command("go", args...)
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0", "GOFLAGS=-buildvcs=false")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, &loadError{err, stderr.String()}
	}
	exports := map[string]string{}
	for dec := json.NewDecoder(bytes.NewReader(out)); ; {
		var p struct{ ImportPath, Export string }
		if err := dec.Decode(&p); err == io.EOF {
			break
		} else if err != nil {
			return nil, err
		}
		exports[p.ImportPath] = p.Export
	}
	imp := importer.ForCompiler(token.NewFileSet(), "gc", func(path string) (io.ReadCloser, error) {
		return os.Open(exports[path])
	})
	pkgs := map[string]*types.Package{}
	for _, p := range publicPaths() {
		pkg, err := imp.Import(modulePath + p)
		if err != nil {
			return nil, err
		}
		pkgs[p] = pkg
	}
	return pkgs, nil
})

type loadError struct {
	err    error
	stderr string
}

func (e *loadError) Error() string { return "go list: " + e.err.Error() + ": " + e.stderr }

func publicPackages(t *testing.T) map[string]*types.Package {
	t.Helper()
	pkgs, err := loadPublic()
	if err != nil {
		t.Fatal(err)
	}
	return pkgs
}
