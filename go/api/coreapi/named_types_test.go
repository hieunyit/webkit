package coreapi_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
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

// TestEnumConstantsCarryTheirTypeName keeps enum constants from competing for one name: without the type prefix,
// two enums with the same value (pending, user...) would make oapi-codegen pick a different name for one of them the
// day the second enum is added, renaming a constant downstream code already uses. oapi-codegen.yaml sets
// compatibility.always-prefix-enum-values; this test fails if that option is dropped.
func TestEnumConstantsCarryTheirTypeName(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "models.gen.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, decl := range f.Decls {
		gd, ok := decl.(*ast.GenDecl)
		if !ok || gd.Tok != token.CONST {
			continue
		}
		for _, spec := range gd.Specs {
			vs := spec.(*ast.ValueSpec)
			typ, ok := vs.Type.(*ast.Ident)
			if !ok {
				continue
			}
			for _, name := range vs.Names {
				if !strings.HasPrefix(name.Name, typ.Name) {
					t.Errorf("%s: enum constant %s does not start with its type name %s; keep "+
						"compatibility.always-prefix-enum-values in go/api/coreapi/oapi-codegen.yaml",
						fset.Position(name.Pos()), name.Name, typ.Name)
				}
			}
		}
	}
}
