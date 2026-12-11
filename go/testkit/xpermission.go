package testkit

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/hieunyit/webkit/go/module"
)

var httpMethods = map[string]bool{"get": true, "put": true, "post": true, "delete": true, "patch": true}

func normPath(p string) string {
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '{' {
			j := strings.IndexByte(p[i:], '}')
			if j > 0 {
				b.WriteString("{}")
				i += j
				continue
			}
		}
		b.WriteByte(p[i])
	}
	return strings.TrimRight(b.String(), "/")
}

// opAuth is what an OpenAPI operation or a router route requires: "public", "authenticated" or a sorted perm list.
func perms2key(perms []string) string {
	c := append([]string(nil), perms...)
	sort.Strings(c)
	return strings.Join(c, ",")
}

// XPermissionProblems returns, keyed by "METHOD path", every disagreement between the OpenAPI documents and routes.
// Operations with x-protocol scim and x-root-path are outside /api/v1 and skipped, as are /api/v1/scim routes.
func XPermissionProblems(routes []module.RouteInfo, specs ...[]byte) (map[string]string, error) {
	return xperm(routes, specs)
}

// CheckXPermission verifies, both ways, that every operation of the OpenAPI documents has an x-permission
// (or x-public) equal to what the router registered, and that every registered route is documented.
// routes come from App.Routes (the `routes` command). Operation paths are prefixed with /api/v1.
//
// known maps "METHOD path" to the reason a disagreement is accepted for now (for example a route that checks its
// permission inside the handler). An unknown disagreement fails; a known entry that no longer disagrees also fails,
// so the list cannot rot. Pass nil for a strict check.
func CheckXPermission(t *testing.T, routes []module.RouteInfo, known map[string]string, specs ...[]byte) {
	t.Helper()
	problems, err := xperm(routes, specs)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for id := range problems {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if _, ok := known[id]; !ok {
			t.Errorf("%s: %s", id, problems[id])
		}
	}
	for id, why := range known {
		if _, ok := problems[id]; !ok {
			t.Errorf("known gap %q (%s) no longer applies: remove it", id, why)
		}
	}
}

func xperm(routes []module.RouteInfo, specs [][]byte) (map[string]string, error) {
	spec := map[string]string{} // "METHOD path" -> auth key
	problems := map[string]string{}
	for i, raw := range specs {
		var doc struct {
			Paths map[string]map[string]yaml.Node `yaml:"paths"`
		}
		if err := yaml.Unmarshal(raw, &doc); err != nil {
			return nil, fmt.Errorf("spec %d: %w", i, err)
		}
		for path, item := range doc.Paths {
			if n, ok := item["x-root-path"]; ok {
				var root bool
				_ = n.Decode(&root)
				if root {
					continue
				}
			}
			if _, ok := item["x-protocol"]; ok { // SCIM: own auth (token), served at /scim/v2
				continue
			}
			for method, node := range item {
				if !httpMethods[method] {
					continue
				}
				var op map[string]yaml.Node
				if err := node.Decode(&op); err != nil {
					return nil, fmt.Errorf("spec %d %s %s: %w", i, method, path, err)
				}
				var key string
				var pub bool
				if n, ok := op["x-public"]; ok {
					_ = n.Decode(&pub)
				}
				switch n, ok := op["x-permission"]; {
				case pub:
					key = "public"
				case !ok:
					problems[strings.ToUpper(method)+" "+normPath("/api/v1"+path)] = "has neither x-permission nor x-public"
					continue
				default:
					var list []string
					if n.Kind == yaml.SequenceNode {
						_ = n.Decode(&list)
					} else {
						var s string
						_ = n.Decode(&s)
						list = []string{s}
					}
					key = perms2key(list)
				}
				id := strings.ToUpper(method) + " " + normPath("/api/v1"+path)
				if _, dup := spec[id]; dup {
					problems[id] = "duplicate operation"
				}
				spec[id] = key
			}
		}
	}
	have := map[string]string{}
	for _, r := range routes {
		if strings.HasPrefix(r.Path, "/api/v1/scim/") {
			continue
		}
		id := strings.ToUpper(r.Method) + " " + normPath(r.Path)
		switch {
		case r.Spec.Public:
			have[id] = "public"
		case r.Spec.Authenticated:
			have[id] = "authenticated"
		default:
			have[id] = perms2key(r.Spec.Perms)
		}
	}
	for id, want := range spec {
		got, ok := have[id]
		switch {
		case !ok:
			problems[id] = "OpenAPI declares it but the router has no such route"
		case got != want:
			problems[id] = fmt.Sprintf("x-permission %q but router requires %q", want, got)
		}
	}
	for id := range have {
		if _, ok := spec[id]; !ok {
			problems[id] = "router registers it but OpenAPI does not declare it"
		}
	}
	return problems, nil
}
