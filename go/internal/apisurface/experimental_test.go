package apisurface

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// experimentalDocs list every Experimental symbol, one file per language (ARC-02, docs/adr/ADR-api-stability-tiers.md).
var experimentalDocs = []string{"docs/en/guides/public-api.md", "docs/vi/guides/public-api.md"}

// hasExperimentalMarker reports whether a doc comment has a line starting with "Experimental:" (the Go convention
// for a symbol-level tier, like "Deprecated:").
func hasExperimentalMarker(g *ast.CommentGroup) bool {
	if g == nil {
		return false
	}
	for _, line := range strings.Split(g.Text(), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "Experimental:") {
			return true
		}
	}
	return false
}

// markedSymbols returns "<pkg>.<Symbol>" / "<pkg>.<Type>.<Field|Method>" for every exported symbol of the package in
// dir whose doc comment carries the Experimental marker.
func markedSymbols(t *testing.T, pkgPath, dir string) []string {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var files []*ast.File
	for _, e := range entries {
		if name := e.Name(); e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, e.Name()), nil, parser.ParseComments)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
	}
	var out []string
	add := func(name string) { out = append(out, pkgPath+"."+name) }
	for _, f := range files {
		for _, decl := range f.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if !d.Name.IsExported() || !hasExperimentalMarker(d.Doc) {
					continue
				}
				if d.Recv != nil && len(d.Recv.List) == 1 {
					add(recvName(d.Recv.List[0].Type) + "." + d.Name.Name)
				} else {
					add(d.Name.Name)
				}
			case *ast.GenDecl:
				for _, spec := range d.Specs {
					switch s := spec.(type) {
					case *ast.TypeSpec:
						if !s.Name.IsExported() {
							continue
						}
						if hasExperimentalMarker(s.Doc) || (len(d.Specs) == 1 && hasExperimentalMarker(d.Doc)) {
							add(s.Name.Name)
						}
						var fields *ast.FieldList
						switch ty := s.Type.(type) {
						case *ast.StructType:
							fields = ty.Fields
						case *ast.InterfaceType:
							fields = ty.Methods
						}
						if fields == nil {
							continue
						}
						for _, fl := range fields.List {
							if !hasExperimentalMarker(fl.Doc) {
								continue
							}
							for _, n := range fl.Names {
								if n.IsExported() {
									add(s.Name.Name + "." + n.Name)
								}
							}
						}
					case *ast.ValueSpec:
						if hasExperimentalMarker(s.Doc) || (len(d.Specs) == 1 && hasExperimentalMarker(d.Doc)) {
							for _, n := range s.Names {
								if n.IsExported() {
									add(n.Name)
								}
							}
						}
					}
				}
			}
		}
	}
	return out
}

func recvName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return recvName(x.X)
	case *ast.IndexExpr:
		return recvName(x.X)
	case *ast.Ident:
		return x.Name
	}
	return "?"
}

var experimentalBullet = regexp.MustCompile("^- `([A-Za-z0-9_/.]+)`")

// documentedExperimental parses the bullets (- `module.Symbol`) under the "## Experimental" heading of public-api.md.
func documentedExperimental(t *testing.T, file string) []string {
	t.Helper()
	b, err := os.ReadFile(repoRoot + "/" + file)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	in := false
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "## ") {
			in = strings.TrimSpace(strings.TrimPrefix(line, "## ")) == "Experimental"
			continue
		}
		if in {
			if m := experimentalBullet.FindStringSubmatch(line); m != nil {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// TestARC02_ExperimentalMarkersMatchDocs: every "Experimental:" doc comment in a public package is listed under
// "## Experimental" in public-api.md of both languages and the other way around. Package-level tiers (the Tier column) are
// handled separately; this test covers symbol-level markers.
func TestARC02_ExperimentalMarkersMatchDocs(t *testing.T) {
	var found []string
	for _, p := range publicPaths() {
		found = append(found, markedSymbols(t, p, filepath.Join("../..", p))...)
	}
	slices.Sort(found)
	for _, file := range experimentalDocs {
		documented := documentedExperimental(t, file)
		for _, s := range found {
			if !slices.Contains(documented, s) {
				t.Errorf("%s has an \"Experimental:\" doc comment but is not listed under \"## Experimental\" in %s: add the bullet (or remove the marker)", s, file)
			}
		}
		for _, s := range documented {
			if !slices.Contains(found, s) {
				t.Errorf("%s lists %s as Experimental but its doc comment has no \"Experimental:\" line: add the marker in the Go source (or drop the bullet)", file, s)
			}
		}
	}
	if len(found) == 0 {
		t.Error("no Experimental symbols found: human_tx/machine_tx must stay marked until they leave the tier (ADR-api-stability-tiers)")
	}
}
