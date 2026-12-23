package apisurface

// ARC-03: golden snapshot of every exported signature of the public packages (testdata/api, one file per package).
// tools/apisurface/classify.mjs compares the snapshot of a PR with its base and refuses incompatible changes.
//
// Line format: ["[exp] "] ["[impl:framework] " | "[impl:user] "] <declaration>. Parameter names and comments are not
// recorded. The load is pinned to linux/amd64, no cgo, no build tags (load_test.go).

import (
	"fmt"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

const (
	snapshotDir = "testdata/api"
	updateEnv   = "WEBKIT_API_UPDATE"
	updateHint  = "run `make api-surface-update` and commit go/internal/apisurface/testdata/api"
)

func snapshotFile(pkgPath string) string { return strings.ReplaceAll(pkgPath, "/", "_") + ".txt" }

type surface struct {
	pkg   *types.Package
	path  string
	exp   map[string]bool // "<pkg>.<Symbol>[.<Member>]" marked Experimental
	all   bool            // whole package is experimental
	lines []string
}

func (s *surface) qualifier(p *types.Package) string {
	if p == s.pkg {
		return ""
	}
	return strings.TrimPrefix(p.Path(), modulePath)
}

// add records one declaration; symbol is "Name" or "Name.Member" and decides the [exp] prefix.
func (s *surface) add(symbol, kind, decl string) {
	owner, _, _ := strings.Cut(symbol, ".")
	prefix := ""
	if s.all || s.exp[s.path+"."+owner] || s.exp[s.path+"."+symbol] {
		prefix = "[exp] "
	}
	if kind != "" {
		prefix += "[" + kind + "] "
	}
	s.lines = append(s.lines, prefix+decl)
}

// typeString prints t without parameter names, so renaming a parameter is not a change.
func (s *surface) typeString(t types.Type) string { return types.TypeString(unnamed(t), s.qualifier) }

// unnamed drops the parameter and result names of every function type reachable without crossing a named type.
func unnamed(t types.Type) types.Type {
	switch t := t.(type) {
	case *types.Signature:
		tuple := func(in *types.Tuple) *types.Tuple {
			vars := make([]*types.Var, in.Len())
			for i := range vars {
				vars[i] = types.NewVar(token.NoPos, nil, "", unnamed(in.At(i).Type()))
			}
			return types.NewTuple(vars...)
		}
		return types.NewSignatureType(nil, nil, nil, tuple(t.Params()), tuple(t.Results()), t.Variadic())
	case *types.Pointer:
		return types.NewPointer(unnamed(t.Elem()))
	case *types.Slice:
		return types.NewSlice(unnamed(t.Elem()))
	case *types.Array:
		return types.NewArray(unnamed(t.Elem()), t.Len())
	case *types.Map:
		return types.NewMap(unnamed(t.Key()), unnamed(t.Elem()))
	case *types.Chan:
		return types.NewChan(t.Dir(), unnamed(t.Elem()))
	}
	return t
}

func (s *surface) typeParams(list *types.TypeParamList) string {
	if list.Len() == 0 {
		return ""
	}
	out := make([]string, list.Len())
	for i := range out {
		p := list.At(i)
		out[i] = p.Obj().Name() + " " + s.typeString(p.Constraint())
	}
	return "[" + strings.Join(out, ", ") + "]"
}

// signature is "[type params](params) results".
func (s *surface) signature(sig *types.Signature) string {
	return s.typeParams(sig.TypeParams()) + strings.TrimPrefix(s.typeString(sig), "func")
}

func (s *surface) object(obj types.Object) {
	name := obj.Name()
	switch o := obj.(type) {
	case *types.Func:
		s.add(name, "", "func "+name+s.signature(o.Signature()))
	case *types.Var:
		s.add(name, "", "var "+name+" "+s.typeString(o.Type()))
	case *types.Const:
		s.add(name, "", "const "+name+" "+s.typeString(o.Type())+" = "+o.Val().ExactString())
	case *types.TypeName:
		if a, ok := o.Type().(*types.Alias); ok {
			target := types.Unalias(a)
			s.add(name, "", "type "+name+" = "+s.typeString(target))
			// An alias of an internal type publishes that type's fields and methods under the alias name.
			if n, ok := target.(*types.Named); ok && n.Obj().Pkg() != nil && isInternal(s.qualifier(n.Obj().Pkg())) {
				s.typeBody(name, n)
			}
			return
		}
		s.typeBody(name, o.Type())
	}
}

// typeBody records the declaration line of a type, its exported fields or interface methods, and its method set.
func (s *surface) typeBody(name string, t types.Type) {
	head := "type " + name
	if n, ok := t.(*types.Named); ok {
		head += s.typeParams(n.TypeParams())
	}
	switch u := t.Underlying().(type) {
	case *types.Interface:
		kind := interfaceKind[s.path+"."+name]
		s.add(name, kind, head+" interface")
		if !u.IsMethodSet() { // a type constraint: any change of its terms is a change of this line
			s.add(name, kind, "constraint "+name+" "+s.typeString(u))
		}
		for i := range u.NumMethods() { // includes embedded methods
			m := u.Method(i)
			s.add(name+"."+m.Name(), kind, "ifacemethod "+name+"."+m.Name()+s.signature(m.Signature()))
		}
		return
	case *types.Struct:
		if types.Comparable(t) {
			head += " comparable" // losing comparability breaks == and map keys
		}
		s.add(name, "", head+" struct")
		s.fields(name, u, map[*types.Struct]bool{})
	default:
		s.add(name, "", head+" "+s.typeString(u))
	}
	// Method set of *T, promoted methods included; the receiver tells whether T itself has the method.
	value := types.NewMethodSet(t)
	ptr := types.NewMethodSet(types.NewPointer(t))
	for i := range ptr.Len() {
		m := ptr.At(i).Obj().(*types.Func)
		if !m.Exported() {
			continue
		}
		recv := "*" + name
		if value.Lookup(m.Pkg(), m.Name()) != nil {
			recv = name
		}
		s.add(name+"."+m.Name(), "", "method ("+recv+") "+m.Name()+s.signature(m.Signature()))
	}
}

// fields records exported fields, following embedded structs that are not public types of their own.
func (s *surface) fields(owner string, st *types.Struct, seen map[*types.Struct]bool) {
	seen[st] = true
	for i := range st.NumFields() {
		f := st.Field(i)
		if f.Exported() {
			decl := "field " + owner + "." + f.Name() + " " + s.typeString(f.Type())
			if f.Embedded() {
				decl += " embedded"
			}
			if tag := st.Tag(i); tag != "" {
				decl += " " + strconv.Quote(tag)
			}
			s.add(owner+"."+f.Name(), "", decl)
		}
		if !f.Embedded() {
			continue
		}
		t := types.Unalias(f.Type())
		if p, ok := t.(*types.Pointer); ok {
			t = types.Unalias(p.Elem())
		}
		n, ok := t.(*types.Named)
		if !ok || n.Obj().Pkg() == nil || (n.Obj().Exported() && !isInternal(s.qualifier(n.Obj().Pkg()))) {
			continue
		}
		if inner, ok := n.Underlying().(*types.Struct); ok && !seen[inner] {
			s.fields(owner, inner, seen)
		}
	}
}

// render returns the snapshot of one package: sorted, one declaration per line.
func render(path, tier string, pkg *types.Package, experimental []string) string {
	s := &surface{pkg: pkg, path: path, all: tier == TierExperimental, exp: map[string]bool{}}
	for _, sym := range experimental {
		s.exp[sym] = true
	}
	for _, name := range pkg.Scope().Names() {
		if obj := pkg.Scope().Lookup(name); obj.Exported() {
			s.object(obj)
		}
	}
	// Sort by declaration, not by prefix, so a change of tier or kind stays next to the old line in a diff.
	slices.SortFunc(s.lines, func(a, b string) int {
		if c := strings.Compare(unprefixed(a), unprefixed(b)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	var b strings.Builder
	fmt.Fprintf(&b, "# go/%s: generated by `make api-surface-update`, do not edit.\n", path)
	for _, l := range slices.Compact(s.lines) {
		b.WriteString(strings.ReplaceAll(l, "\n", `\n`) + "\n")
	}
	return b.String()
}

func unprefixed(line string) string {
	for strings.HasPrefix(line, "[") {
		_, rest, ok := strings.Cut(line, "] ")
		if !ok {
			break
		}
		line = rest
	}
	return line
}

// firstDiff describes the lines that differ, at most n of each side.
func firstDiff(want, got string, n int) string {
	only := func(a, b, sign string) []string {
		in := map[string]bool{}
		for _, l := range strings.Split(b, "\n") {
			in[l] = true
		}
		var out []string
		for _, l := range strings.Split(a, "\n") {
			if !in[l] && len(out) < n {
				out = append(out, sign+l)
			}
		}
		return out
	}
	return strings.Join(append(only(want, got, "  - "), only(got, want, "  + ")...), "\n")
}

func TestAPISurface(t *testing.T) {
	pkgs := publicPackages(t)
	update := os.Getenv(updateEnv) == "1"
	if update {
		if err := os.MkdirAll(snapshotDir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	wanted := map[string]bool{}
	for _, p := range public {
		file := filepath.Join(snapshotDir, snapshotFile(p.Path))
		wanted[file] = true
		got := render(p.Path, p.Tier, pkgs[p.Path], markedSymbols(t, p.Path, filepath.Join("../..", p.Path)))
		if update {
			if err := os.WriteFile(file, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(file)
		if err != nil {
			t.Errorf("go/%s has no API snapshot (%v): %s", p.Path, err, updateHint)
		} else if string(want) != got {
			t.Errorf("go/%s: the public API differs from the snapshot %s: %s\n%s", p.Path, file, updateHint,
				firstDiff(string(want), got, 20))
		}
	}
	files, err := filepath.Glob(filepath.Join(snapshotDir, "*.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		switch {
		case wanted[f]:
		case update:
			if err := os.Remove(f); err != nil {
				t.Fatal(err)
			}
		default:
			t.Errorf("%s belongs to no public package: %s", f, updateHint)
		}
	}
}
