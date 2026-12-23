package apisurface

import (
	"go/types"
	"slices"
	"testing"
)

// exportedInterfaces lists "<public package>.<Type>" for every exported type whose underlying type is an interface,
// aliases included.
func exportedInterfaces(t *testing.T) []string {
	t.Helper()
	var out []string
	for path, pkg := range publicPackages(t) {
		scope := pkg.Scope()
		for _, name := range scope.Names() {
			tn, ok := scope.Lookup(name).(*types.TypeName)
			if !ok || !tn.Exported() {
				continue
			}
			if types.IsInterface(tn.Type()) {
				out = append(out, path+"."+name)
			}
		}
	}
	slices.Sort(out)
	return out
}

// TestARC05_EveryPublicInterfaceHasAKind: a new exported interface cannot ship without saying who implements it,
// because that decides whether it may ever gain a method (docs/adr/ADR-interface-evolution.md).
func TestARC05_EveryPublicInterfaceHasAKind(t *testing.T) {
	found := exportedInterfaces(t)
	for _, name := range found {
		if _, ok := interfaceKind[name]; !ok {
			t.Errorf("interface %s has no kind: add it to interfaceKind in go/internal/apisurface/kinds_test.go "+
				"(docs/adr/ADR-interface-evolution.md; use impl:user when downstream code may implement it)", name)
		}
	}
	for name, kind := range interfaceKind {
		if !slices.Contains(found, name) {
			t.Errorf("interfaceKind lists %s, which is not an exported interface of a public package: drop it", name)
		}
		if kind != kindImplFramework && kind != kindImplUser {
			t.Errorf("interfaceKind[%s] = %q: use %q or %q", name, kind, kindImplFramework, kindImplUser)
		}
	}
}
