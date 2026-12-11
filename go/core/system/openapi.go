package system

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// OpenAPIProvider is the optional interface a business module implements to contribute its OpenAPI 3.1 document
// (YAML or JSON, usually the go:embed of api/<module>.openapi.yaml) to the merged reference served at /api/docs and
// /api/openapi.json (spec 10.1: "spec lõi và module gộp thành một trang tại /api/docs").
//
// Rules applied by the merge (MergeOpenAPI):
//   - $ref into the core spec (any relative file ref ending in "core.openapi.yaml#...") is rewritten to the merged
//     document's own components, so modules reuse Problem, Page, UserRef... instead of redefining them.
//   - the module's own components are namespaced "<module>.<Name>" (e.g. inventory.Resource) and its local
//     "#/components/..." refs are rewritten accordingly, so two modules may both declare "Item".
//   - paths are prefixed by the module mount: servers[0].url of the module minus the core base "/api/v1"
//     (no servers, or "/api/v1", means no prefix).
//   - a path+method already served by the core or another module, a duplicate operationId, a $ref to any other
//     external file and a dangling $ref are errors; SetRegistry returns them, so the server refuses to start.
type OpenAPIProvider interface {
	OpenAPI() []byte
}

// ModuleSpec is one module's contribution to MergeOpenAPI.
type ModuleSpec struct {
	Module string // namespace for components; the module Name()
	Spec   []byte // YAML or JSON OpenAPI 3.x document
}

var (
	componentNameRe = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	pathParamRe     = regexp.MustCompile(`\{[^}]*\}`)
)

var httpMethods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// MergeOpenAPI merges the core OpenAPI document with every module document and returns the result as JSON.
// It is deterministic (map keys are sorted by encoding/json) and fails on any conflict, see OpenAPIProvider.
func MergeOpenAPI(core []byte, mods []ModuleSpec) ([]byte, error) {
	doc, err := decodeSpec(core)
	if err != nil {
		return nil, fmt.Errorf("openapi: core spec: %w", err)
	}
	coreBase := firstServerURL(doc)
	if coreBase == "" {
		coreBase = "/api/v1"
	}
	paths := mapAt(doc, "paths")
	doc["paths"] = paths
	comps := mapAt(doc, "components")
	doc["components"] = comps

	// Index what the core already serves: "METHOD /normalized/path" and operationIds.
	routes := map[string]string{}
	opIDs := map[string]string{}
	for p, item := range paths {
		for _, m := range httpMethods {
			if op, ok := asMap(item)[m]; ok {
				routes[routeKey(m, p)] = "core"
				if id, _ := asMap(op)["operationId"].(string); id != "" {
					opIDs[id] = "core"
				}
			}
		}
	}

	var tags []any
	if t, ok := doc["tags"].([]any); ok {
		tags = t
	}
	seenTags := map[string]bool{}
	for _, t := range tags {
		if n, _ := asMap(t)["name"].(string); n != "" {
			seenTags[n] = true
		}
	}

	var errs []error
	for _, ms := range mods {
		if !componentNameRe.MatchString(ms.Module) {
			errs = append(errs, fmt.Errorf("openapi: module %q: invalid namespace", ms.Module))
			continue
		}
		md, err := decodeSpec(ms.Spec)
		if err != nil {
			errs = append(errs, fmt.Errorf("openapi: module %s: %w", ms.Module, err))
			continue
		}
		prefix, err := mountPrefix(coreBase, firstServerURL(md))
		if err != nil {
			errs = append(errs, fmt.Errorf("openapi: module %s: %w", ms.Module, err))
			continue
		}
		var refErr error
		rewritten := rewriteRefs(md, ms.Module, &refErr)
		if refErr != nil {
			errs = append(errs, fmt.Errorf("openapi: module %s: %w", ms.Module, refErr))
			continue
		}
		md = asMap(rewritten)
		modSecurity, hasModSecurity := md["security"]

		for kind, v := range mapAt(md, "components") {
			dst := mapAt(comps, kind)
			comps[kind] = dst
			for name, c := range asMap(v) {
				full := ms.Module + "." + name
				if _, dup := dst[full]; dup {
					errs = append(errs, fmt.Errorf("openapi: module %s: component %s/%s collides", ms.Module, kind, full))
					continue
				}
				dst[full] = c
			}
		}

		for _, p := range slices.Sorted(maps.Keys(mapAt(md, "paths"))) {
			item := asMap(mapAt(md, "paths")[p])
			full := prefix + p
			for _, m := range httpMethods {
				op, ok := item[m]
				if !ok {
					continue
				}
				key := routeKey(m, full)
				if owner, dup := routes[key]; dup {
					errs = append(errs, fmt.Errorf("openapi: module %s: %s %s already declared by %s", ms.Module, strings.ToUpper(m), full, owner))
					continue
				}
				routes[key] = ms.Module
				opm := asMap(op)
				if id, _ := opm["operationId"].(string); id != "" {
					if owner, dup := opIDs[id]; dup {
						errs = append(errs, fmt.Errorf("openapi: module %s: operationId %q already used by %s", ms.Module, id, owner))
					}
					opIDs[id] = ms.Module
				}
				if _, has := opm["security"]; !has && hasModSecurity {
					opm["security"] = modSecurity
				}
			}
			if existing, ok := paths[full]; ok {
				// Same template served by core/another module for other methods: merge the operations.
				dst := asMap(existing)
				for k, v := range item {
					if _, taken := dst[k]; !taken {
						dst[k] = v
					}
				}
			} else {
				paths[full] = item
			}
		}

		if mt, ok := md["tags"].([]any); ok {
			for _, t := range mt {
				if n, _ := asMap(t)["name"].(string); n != "" && !seenTags[n] {
					seenTags[n] = true
					tags = append(tags, t)
				}
			}
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	if tags != nil {
		doc["tags"] = tags
	}
	if dangling := danglingRefs(doc); len(dangling) > 0 {
		return nil, fmt.Errorf("openapi: dangling $ref after merge: %s", strings.Join(dangling, ", "))
	}
	return json.Marshal(doc)
}

// decodeSpec parses YAML (a superset of JSON) into map[string]any with string keys only (YAML allows 200: keys).
func decodeSpec(b []byte) (map[string]any, error) {
	var raw any
	if err := yaml.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	m, ok := normalize(raw).(map[string]any)
	if !ok {
		return nil, errors.New("not an OpenAPI object")
	}
	if v, _ := m["openapi"].(string); !strings.HasPrefix(v, "3.") {
		return nil, fmt.Errorf("unsupported openapi version %q", v)
	}
	return m, nil
}

func normalize(v any) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			t[k] = normalize(x)
		}
		return t
	case map[any]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[fmt.Sprint(k)] = normalize(x)
		}
		return out
	case []any:
		for i, x := range t {
			t[i] = normalize(x)
		}
		return t
	default:
		return v
	}
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func mapAt(m map[string]any, key string) map[string]any {
	if v := asMap(m[key]); v != nil {
		return v
	}
	return map[string]any{}
}

func firstServerURL(doc map[string]any) string {
	if s, ok := doc["servers"].([]any); ok && len(s) > 0 {
		u, _ := asMap(s[0])["url"].(string)
		return strings.TrimRight(u, "/")
	}
	return ""
}

// mountPrefix: module server "/api/v1/billing" under core base "/api/v1" -> "/billing".
func mountPrefix(coreBase, modBase string) (string, error) {
	if modBase == "" || modBase == coreBase {
		return "", nil
	}
	if strings.HasPrefix(modBase, coreBase+"/") {
		return strings.TrimPrefix(modBase, coreBase), nil
	}
	return "", fmt.Errorf("servers[0].url %q is not under the API base %q", modBase, coreBase)
}

func routeKey(method, path string) string {
	return strings.ToUpper(method) + " " + pathParamRe.ReplaceAllString(path, "{}")
}

// rewriteRefs returns a copy-in-place of v where core-file refs become local and module-local component refs are
// namespaced. Other external refs set *err.
func rewriteRefs(v any, ns string, err *error) any {
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if s, ok := x.(string); ok && k == "$ref" {
				t[k] = rewriteRef(s, ns, err)
				continue
			}
			if mm := asMap(x); k == "mapping" && mm != nil {
				// discriminator.mapping values are refs too; non-string values are a property named "mapping".
				for mk, mv := range mm {
					if s, ok := mv.(string); ok && strings.Contains(s, "#") {
						mm[mk] = rewriteRef(s, ns, err)
					} else {
						mm[mk] = rewriteRefs(mv, ns, err)
					}
				}
				continue
			}
			t[k] = rewriteRefs(x, ns, err)
		}
		return t
	case []any:
		for i, x := range t {
			t[i] = rewriteRefs(x, ns, err)
		}
		return t
	default:
		return v
	}
}

func rewriteRef(ref, ns string, err *error) string {
	file, frag, hasFrag := strings.Cut(ref, "#")
	switch {
	case file == "" && hasFrag:
		// Local ref: namespace the component name (#/components/<kind>/<Name>[/...]).
		parts := strings.SplitN(strings.TrimPrefix(frag, "/"), "/", 4)
		if len(parts) >= 3 && parts[0] == "components" {
			parts[2] = ns + "." + parts[2]
			return "#/" + strings.Join(parts, "/")
		}
		return ref
	case strings.HasSuffix(file, "core.openapi.yaml") && hasFrag:
		return "#" + frag
	default:
		if *err == nil {
			*err = fmt.Errorf("unsupported external $ref %q (only core.openapi.yaml and local refs are merged)", ref)
		}
		return ref
	}
}

// danglingRefs lists local refs whose target component does not exist.
func danglingRefs(doc map[string]any) []string {
	comps := mapAt(doc, "components")
	seen := map[string]bool{}
	var walk func(v any)
	walk = func(v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, x := range t {
				if s, ok := x.(string); ok && k == "$ref" {
					parts := strings.SplitN(strings.TrimPrefix(s, "#/"), "/", 4)
					if len(parts) >= 3 && parts[0] == "components" {
						if _, ok := asMap(comps[parts[1]])[parts[2]]; !ok {
							seen[s] = true
						}
					}
					continue
				}
				walk(x)
			}
		case []any:
			for _, x := range t {
				walk(x)
			}
		}
	}
	walk(doc)
	out := make([]string, 0, len(seen))
	for s := range seen {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
