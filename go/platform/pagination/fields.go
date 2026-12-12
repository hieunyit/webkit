package pagination

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
)

// Sparse fieldsets and expansion (spec 4 "fields", "expand"; A50).
//
// A resource opts in by declaring its allowlists: ListSource.Fields / ListSource.Expand for lists, One.Fields /
// One.Expand for a single object. Then
//
//	?fields=id,name,attrs.ip_address   keeps only those members of every item ("id" is always kept); a name
//	                                   outside the allowlist is 400 invalid_request (parameter "fields")
//	?expand=owner_user                 runs the expand hook, and keeps the expanded member under ?fields=
//
// An allowlist entry is a JSON member name, a dotted path into a nested object ("attrs.ip_address"), or "name.*"
// to allow any key below a map member ("labels.*" allows fields=labels.env). Without a Fields allowlist the
// parameter is parsed but not applied (the pre-A50 behaviour).

// One is the projection allowlist of a single-object GET (ServeOne).
type One[T any] struct {
	// Fields allowlists ?fields= (see above); nil ignores the parameter.
	Fields []string
	// Expand maps each supported ?expand= value to a hook enriching the object in place (called with a one-item
	// slice, so a list's hook can be reused). Nil ignores the parameter; set, any other value is 400.
	Expand map[string]func(ctx context.Context, items []T) error
}

// ServeOne writes item as the 200 JSON response of a single-object GET after applying ?expand= and ?fields= under
// o's allowlists, or the 400 problem for a value outside them. Set the ETag (etag.Set/CheckIfNoneMatch) before.
func ServeOne[T any](w http.ResponseWriter, r *http.Request, item T, o One[T]) {
	q := r.URL.Query()
	fields, expand := splitCSV(strings.TrimSpace(q.Get("fields"))), splitCSV(strings.TrimSpace(q.Get("expand")))
	if err := checkExpand(expand, o.Expand != nil, func(e string) bool { return o.Expand[e] != nil }); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if err := CheckFields(fields, o.Fields); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items := []T{item}
	for i, e := range expand {
		if hook := o.Expand[e]; hook != nil && !slices.Contains(expand[:i], e) {
			if err := hook(r.Context(), items); err != nil {
				httpx.Fail(w, r, err)
				return
			}
		}
	}
	if o.Fields == nil || len(fields) == 0 {
		httpx.JSON(w, http.StatusOK, items[0])
		return
	}
	out, err := Project(items[0], keep(fields, expand))
	if err != nil {
		httpx.Fail(w, r, apierr.Internal(err))
		return
	}
	httpx.JSON(w, http.StatusOK, out)
}

func checkExpand(expand []string, enforced bool, known func(string) bool) error {
	if !enforced {
		return nil
	}
	for _, e := range expand {
		if !known(e) {
			return apierr.InvalidRequest(fmt.Sprintf("expand %q is not supported", e))
		}
	}
	return nil
}

// CheckFields returns 400 invalid_request naming the first requested field outside allow (nil allow: anything goes).
func CheckFields(fields, allow []string) error {
	if allow == nil {
		return nil
	}
	for _, f := range fields {
		if f == "id" || fieldAllowed(f, allow) {
			continue
		}
		e := apierr.InvalidRequest(fmt.Sprintf("fields: %q is not a selectable field", f))
		e.Fields = []apierr.FieldError{apierr.Param("fields", apierr.FieldNotInEnum, fmt.Sprintf("%q is not a selectable field", f))}
		return e
	}
	return nil
}

func fieldAllowed(f string, allow []string) bool {
	if slices.Contains(allow, f) {
		return true
	}
	for _, a := range allow {
		if p, ok := strings.CutSuffix(a, ".*"); ok && strings.HasPrefix(f, p+".") && len(f) > len(p)+1 {
			return true
		}
	}
	return false
}

func keep(fields, expand []string) []string {
	out := append([]string{"id"}, fields...)
	return append(out, expand...)
}

// Project returns v (any JSON-marshalable value) reduced to the members named by paths ("a", "a.b"); a path that
// does not exist in v is skipped. Numbers keep their exact JSON text.
func Project(v any, paths []string) (map[string]any, error) {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var src map[string]any
	if err := dec.Decode(&src); err != nil {
		return nil, fmt.Errorf("pagination.Project: %T is not a JSON object: %w", v, err)
	}
	out := map[string]any{}
	for _, p := range paths {
		copyPath(out, src, strings.Split(p, "."))
	}
	return out, nil
}

func copyPath(dst, src map[string]any, parts []string) {
	val, ok := src[parts[0]]
	if !ok {
		return
	}
	if len(parts) == 1 {
		dst[parts[0]] = val
		return
	}
	sub, ok := val.(map[string]any)
	if !ok {
		return
	}
	next, ok := dst[parts[0]].(map[string]any)
	if !ok {
		if _, whole := dst[parts[0]]; whole { // the whole member is already kept
			return
		}
		next = map[string]any{}
		dst[parts[0]] = next
	}
	copyPath(next, sub, parts[1:])
}

// projectPage applies ?fields= to a page's items (ServeList).
func projectPage[T any](pg Page[T], fields, expand []string) (Page[map[string]any], error) {
	items := make([]map[string]any, len(pg.Items))
	ks := keep(fields, expand)
	for i, it := range pg.Items {
		m, err := Project(it, ks)
		if err != nil {
			return Page[map[string]any]{}, err
		}
		items[i] = m
	}
	return Page[map[string]any]{Items: items, NextPageToken: pg.NextPageToken, TotalSize: pg.TotalSize, HiddenCount: pg.HiddenCount}, nil
}

// ProjectItems applies ?fields= under allow to resp["items"] (any slice of JSON objects) for list handlers that
// build their own envelope: 400 invalid_request for a field outside allow (call it before querying, then again on
// the response: the check is cheap), no change without ?fields=.
func ProjectItems(r *http.Request, resp map[string]any, allow []string) error {
	fields := splitCSV(strings.TrimSpace(r.URL.Query().Get("fields")))
	if err := CheckFields(fields, allow); err != nil || len(fields) == 0 || resp == nil || resp["items"] == nil {
		return err
	}
	raw, err := json.Marshal(resp["items"])
	if err != nil {
		return apierr.Internal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var items []map[string]any
	if err := dec.Decode(&items); err != nil {
		return apierr.Internal(fmt.Errorf("pagination.ProjectItems: items are not JSON objects: %w", err))
	}
	ks := keep(fields, splitCSV(strings.TrimSpace(r.URL.Query().Get("expand"))))
	out := make([]map[string]any, len(items))
	for i, it := range items {
		out[i] = map[string]any{}
		for _, p := range ks {
			copyPath(out[i], it, strings.Split(p, "."))
		}
	}
	resp["items"] = out
	return nil
}
