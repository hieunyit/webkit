// Package apisurface guards the public Go API of webkit (X8, docs/vi/guides/public-api.md): only the packages listed
// in public may live outside go/internal. Adding a public package is a deliberate API decision: update the list,
// docs/vi/guides/public-api.md and docs/DECISIONS.md together.
package apisurface

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Tier values of a public package (docs/adr/ADR-api-stability-tiers.md, ARC-02). stable is the default.
const (
	TierStable       = "stable"
	TierExperimental = "experimental"
	TierTestSupport  = "test-support"
)

// public is the complete importable surface of github.com/hieunyit/webkit/go/... (paths relative to go/), with the
// stability tier of each package. It is the single source: the table in docs/vi/guides/public-api.md and every prose
// count of public packages are checked against it by docs_test.go.
var public = []struct{ Path, Tier string }{
	{"api/coreapi", TierStable},
	{"module", TierStable},
	{"module/moduletest", TierTestSupport}, // plan v2 A6: light fakes for plugin unit tests
	{"platform/batch", TierStable},
	{"platform/config", TierStable},
	{"platform/crud", TierStable},
	{"platform/dataset", TierStable}, // R2
	{"platform/db", TierStable},
	{"platform/errors", TierStable},
	{"platform/etag", TierStable},
	{"platform/httpx", TierStable},
	{"platform/idempotency", TierStable},
	{"platform/pagination", TierStable},
	{"platform/query", TierStable},
	{"platform/twophase", TierExperimental}, // R3: one consumer so far (plugins/inventory attachments)
	{"platform/upload", TierStable},         // R3
	{"platform/validate", TierStable},
	{"testkit", TierTestSupport},
	{"testkit/contract", TierTestSupport},
	{"webkit", TierStable},
}

// publicPaths returns the paths of public, in list order.
func publicPaths() []string {
	out := make([]string, len(public))
	for i, p := range public {
		out[i] = p.Path
	}
	return out
}

// goPackages returns the directories under root (relative, slash-separated) holding at least one non-test .go file.
func goPackages(t *testing.T, root string) []string {
	t.Helper()
	seen := map[string]bool{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if n := d.Name(); n == "testdata" || (strings.HasPrefix(n, ".") && p != root) || strings.HasPrefix(n, "_") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, "_test.go") {
			rel, err := filepath.Rel(root, filepath.Dir(p))
			if err != nil {
				return err
			}
			seen[filepath.ToSlash(rel)] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

func isInternal(rel string) bool {
	return rel == "internal" || strings.HasPrefix(rel, "internal/") || strings.Contains(rel, "/internal/") || strings.HasSuffix(rel, "/internal")
}

func TestL_X8_PublicPackagesAreAllowListed(t *testing.T) {
	pkgs := goPackages(t, "../..")
	var got []string
	for _, p := range pkgs {
		if !isInternal(p) {
			got = append(got, p)
		}
	}
	for _, p := range got {
		if !slices.Contains(publicPaths(), p) {
			t.Errorf("go/%s is importable by downstream apps but not in the public allow-list: move it under go/internal/ "+
				"or, if it is a deliberate public API, add it here, to docs/vi/guides/public-api.md and docs/DECISIONS.md", p)
		}
	}
	for _, p := range publicPaths() {
		if !slices.Contains(got, p) {
			t.Errorf("allow-listed public package go/%s no longer exists: drop it from the list and the docs", p)
		}
	}
}

// Code outside go/ (examples, cmd, tools) is written like a downstream app: it must not reach into go/internal.
// The Go toolchain already refuses such imports at build time; this test reports them with a pointer to the docs.
func TestL_X8_OutsideCodeUsesPublicSurfaceOnly(t *testing.T) {
	for _, dir := range []string{"../../../examples", "../../../cmd", "../../../tools"} {
		err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			if d.IsDir() || (!strings.HasSuffix(p, ".go") && !strings.HasSuffix(p, ".mjs")) {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if strings.Contains(string(b), "hieunyit/webkit/go/internal/") {
				t.Errorf("%s imports github.com/hieunyit/webkit/go/internal/...: use the public API (docs/vi/guides/public-api.md)", p)
			}
			return nil
		})
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}
