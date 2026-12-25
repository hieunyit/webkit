package coreapi_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// TestGeneratedModelsHaveNoAnonymousStructs keeps the models source-compatible under additive OpenAPI changes: an inline
// object schema becomes an anonymous Go struct, and adding an optional property to it changes the struct's identity,
// which breaks every downstream literal or variable of that type. Nested objects in api/core.openapi.yaml must be named
// schemas under components/schemas, referenced with $ref.
func TestGeneratedModelsHaveNoAnonymousStructs(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "models.gen.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.TYPE {
			continue
		}
		for _, spec := range gd.Specs {
			ts := spec.(*ast.TypeSpec)
			check := func(owner string, expr ast.Expr) {
				ast.Inspect(expr, func(n ast.Node) bool {
					if _, ok := n.(*ast.StructType); ok {
						t.Errorf("%s: %s uses an anonymous struct; give the inline object a name under components/schemas "+
							"in api/core.openapi.yaml, reference it with $ref and run make gen-api",
							fset.Position(n.Pos()), owner)
						return false
					}
					return true
				})
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				check("type "+ts.Name.Name, ts.Type)
				continue
			}
			for _, field := range st.Fields.List {
				owner := ts.Name.Name + " (embedded field)"
				if len(field.Names) > 0 {
					owner = ts.Name.Name + "." + field.Names[0].Name
				}
				check(owner, field.Type)
			}
		}
	}
}
