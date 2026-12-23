package apisurface

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// ARC-10 (N-18, ARCH-01): the import graph between core components and from public packages into internal/core is
// locked by an allow-list. A new edge is a deliberate decision: add it here in the same change, with the reason in
// the PR. An edge that no longer exists must be removed, so the list stays exact. Test files are not counted.

const corePrefix = "github.com/hieunyit/webkit/go/internal/core/"

// allowedCoreEdges lists, per core component (go/internal/core/<component>, sub-packages included), the other core
// components it imports.
var allowedCoreEdges = map[string][]string{
	"auth":    {"audit"},
	"dataio":  {"audit", "auth"},
	"iam":     {"audit", "auth", "rbac"},
	"mcp":     {"auth", "search"},
	"me":      {"auth", "rbac"},
	"notify":  {"auth"},
	"privacy": {"settings"},
	"rbac":    {"auth"},
	"search":  {"rbac"},
	"sso":     {"auth", "rbac"},
	"storage": {"dataio"},
	"system":  {"settings"},
}

// coreCompositionRoots are the public packages that wire the core together; they may import any core component.
var coreCompositionRoots = []string{"webkit", "testkit"}

// allowedPublicToCore lists the other public packages (relative to go/) that still import a core component.
var allowedPublicToCore = map[string][]string{
	// TODO(ARC-11): platform/batch uses audit.Deferred / WithBatchID; remove this exception with ARC-11.
	"platform/batch": {"audit"},
}

// importsOf calls fn for every non-test .go file under root (relative to root: the file's directory) and each of its
// import paths.
func importsOf(t *testing.T, root string, fn func(dir, path string)) {
	t.Helper()
	fset := token.NewFileSet()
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
		if !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, p, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, filepath.Dir(p))
		if err != nil {
			return err
		}
		for _, im := range f.Imports {
			path, err := strconv.Unquote(im.Path.Value)
			if err != nil {
				return err
			}
			fn(filepath.ToSlash(rel), path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// coreComponent returns the core component an import path belongs to, or "".
func coreComponent(path string) string {
	rest, ok := strings.CutPrefix(path, corePrefix)
	if !ok {
		return ""
	}
	c, _, _ := strings.Cut(rest, "/")
	return c
}

// edgeSet collects "from -> to" edges with one example file directory each.
type edgeSet map[[2]string]string

func checkEdges(t *testing.T, what string, got edgeSet, allowed map[string][]string, hint string) {
	t.Helper()
	for e, dir := range got {
		if !slices.Contains(allowed[e[0]], e[1]) {
			t.Errorf("new %s import %s -> internal/core/%s (in go/%s): %s", what, e[0], e[1], dir, hint)
		}
	}
	for from, tos := range allowed {
		for _, to := range tos {
			if _, ok := got[[2]string{from, to}]; !ok {
				t.Errorf("allow-listed %s import %s -> internal/core/%s no longer exists: remove it from the list in "+
					"go/internal/apisurface/coreimports_test.go", what, from, to)
			}
		}
	}
}

func TestARC10_CoreImportEdgesAreAllowListed(t *testing.T) {
	got := edgeSet{}
	importsOf(t, "../core", func(dir, path string) {
		from, _, _ := strings.Cut(dir, "/")
		if to := coreComponent(path); to != "" && to != from {
			got[[2]string{from, to}] = "internal/core/" + dir
		}
	})
	if len(got) == 0 {
		t.Fatal("no core import found: wrong root?")
	}
	checkEdges(t, "core", got, allowedCoreEdges,
		"core components form a fixed DAG. If the dependency is intended, add it to allowedCoreEdges in "+
			"go/internal/apisurface/coreimports_test.go (and say why in the PR); otherwise depend on an interface "+
			"in go/module or move the shared code down")
}

func TestARC10_PublicPackagesDoNotImportCore(t *testing.T) {
	got := edgeSet{}
	importsOf(t, "../..", func(dir, path string) {
		if isInternal(dir) || slices.Contains(coreCompositionRoots, dir) {
			return
		}
		if to := coreComponent(path); to != "" {
			got[[2]string{dir, to}] = dir
		}
	})
	checkEdges(t, "public", got, allowedPublicToCore,
		"a public package must not depend on internal/core (downstream code would reach core internals through it). "+
			"Use a go/module interface or a go/internal/platform helper; only the composition roots "+
			strings.Join(coreCompositionRoots, ", ")+" wire core components")
}
