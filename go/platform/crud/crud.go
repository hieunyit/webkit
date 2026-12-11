// Package crud holds the write-side helpers of a module (L4): field diffs for the audit trail, JSON Merge Patch
// applied onto a row struct, the locked read-modify-write of a versioned row (If-Match), and an adapter turning a
// natural-key import into a module.ImportKindV2. Every helper is opt-in and leaves authorization, the transaction
// (module.Write) and the audit/event shape (module.Change) to the module.
package crud

import (
	"context"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/platform/etag"
)

// Diff compares two values of the same struct type field by field, by JSON name, and returns the audit changes
// {"before": {name: old}, "after": {name: new}} of the fields that differ (reflect.DeepEqual), or nil when none
// does. fields limits the comparison to those JSON names; with none, every exported field that has a JSON name
// (json:"-" excluded, embedded structs flattened like encoding/json) is compared, so secrets hidden from the API
// stay out of the audit trail too.
func Diff[T any](before, after T, fields ...string) map[string]any {
	b, a := reflect.ValueOf(before), reflect.ValueOf(after)
	if b.Kind() == reflect.Pointer {
		b, a = b.Elem(), a.Elem()
	}
	if b.Kind() != reflect.Struct {
		return nil
	}
	old, cur := map[string]any{}, map[string]any{}
	for name, path := range jsonFields(b.Type()) {
		if len(fields) > 0 && !slices.Contains(fields, name) {
			continue
		}
		x, y := b.FieldByIndex(path).Interface(), a.FieldByIndex(path).Interface()
		if !reflect.DeepEqual(x, y) {
			old[name], cur[name] = x, y
		}
	}
	if len(cur) == 0 {
		return nil
	}
	return map[string]any{"before": old, "after": cur}
}

// jsonFields maps each JSON name of struct t to its field index path (embedded structs without a JSON name are
// flattened; an outer field wins over an embedded one).
func jsonFields(t reflect.Type) map[string][]int {
	out := map[string][]int{}
	var walk func(t reflect.Type, prefix []int)
	walk = func(t reflect.Type, prefix []int) {
		for i := range t.NumField() {
			f := t.Field(i)
			tag := f.Tag.Get("json")
			name, _, _ := strings.Cut(tag, ",")
			path := append(append([]int(nil), prefix...), i)
			switch {
			case tag == "-" || !f.IsExported() && !f.Anonymous:
			case f.Anonymous && name == "" && f.Type.Kind() == reflect.Struct:
				defer walk(f.Type, path) // after this level's own fields
			case name == "":
				if _, ok := out[f.Name]; !ok {
					out[f.Name] = path
				}
			default:
				if _, ok := out[name]; !ok {
					out[name] = path
				}
			}
		}
	}
	walk(t, nil)
	return out
}

// Apply copies a decoded JSON Merge Patch onto dst (a pointer to the row struct), matching fields by JSON name:
//
//   - a non-nil *V patch field sets dst's V (or *V) field; a nil one (absent) leaves it unchanged;
//   - a map[string]*V patch field merges into dst's map[string]V: non-nil values set, null values delete. dst's
//     map is replaced by an edited copy, never mutated, so Diff against the original row still sees the change.
//
// A JSON null cannot clear a field through a *V (it decodes as absent); handle such fields explicitly. Only the
// fields declared in the patch struct can change: that struct is the allowlist of writable fields. A patch field
// with no matching dst field or an unsupported type is a programming error.
func Apply(dst, patch any) error {
	d, p := reflect.ValueOf(dst), reflect.Indirect(reflect.ValueOf(patch))
	if d.Kind() != reflect.Pointer || d.Elem().Kind() != reflect.Struct || p.Kind() != reflect.Struct {
		return fmt.Errorf("crud.Apply: want pointer to struct and struct, got %T and %T", dst, patch)
	}
	d = d.Elem()
	dstFields := jsonFields(d.Type())
	for name, ppath := range jsonFields(p.Type()) {
		pv := p.FieldByIndex(ppath)
		dpath, ok := dstFields[name]
		if !ok {
			return fmt.Errorf("crud.Apply: %s has no field %q", d.Type(), name)
		}
		dv := d.FieldByIndex(dpath)
		switch {
		case pv.Kind() == reflect.Pointer && pv.IsNil(), pv.Kind() == reflect.Map && pv.IsNil():
		case pv.Kind() == reflect.Pointer && pv.Elem().Type() == dv.Type():
			dv.Set(pv.Elem())
		case pv.Kind() == reflect.Pointer && pv.Type() == dv.Type():
			cp := reflect.New(pv.Elem().Type())
			cp.Elem().Set(pv.Elem())
			dv.Set(cp)
		case pv.Kind() == reflect.Map && dv.Kind() == reflect.Map && pv.Type().Elem().Kind() == reflect.Pointer &&
			pv.Type().Elem().Elem() == dv.Type().Elem() && pv.Type().Key() == dv.Type().Key():
			next := reflect.MakeMapWithSize(dv.Type(), dv.Len()+pv.Len())
			for it := dv.MapRange(); it.Next(); {
				next.SetMapIndex(it.Key(), it.Value())
			}
			for it := pv.MapRange(); it.Next(); {
				if it.Value().IsNil() {
					next.SetMapIndex(it.Key(), reflect.Value{}) // delete
				} else {
					next.SetMapIndex(it.Key(), it.Value().Elem())
				}
			}
			dv.Set(next)
		default:
			return fmt.Errorf("crud.Apply: patch field %q (%s) does not fit %s", name, pv.Type(), dv.Type())
		}
	}
	return nil
}

// Rows tells Update how to lock, version and store one versioned row type T.
type Rows[T any] struct {
	// Lock loads the row with a row lock (SELECT ... FOR UPDATE) in tx; an unknown id is 404 (db.NotFound).
	Lock func(ctx context.Context, tx pgx.Tx, id uuid.UUID) (T, error)
	// Store writes next and bumps its version (UPDATE ... WHERE id = $1 AND version = $2); a lost race should be
	// 412 etag_mismatch.
	Store func(ctx context.Context, tx pgx.Tx, next T) (T, error)
	// Version is the row version the ETag is built from.
	Version func(T) int64
}

// Update is the locked read-modify-write of an HTTP handler, inside the caller's transaction (module.Write):
// Lock the row, check If-Match against its version (428 when absent, 412 when stale), let edit change a copy, and
// Store it only when Diff(cur, next, fields...) is not empty. It returns the stored row and that diff; diff nil
// means nothing changed: no write, no version bump, and the caller should not audit (return a nil Change).
// edit must replace maps/slices it changes rather than mutate them (Apply does).
func (s Rows[T]) Update(r *http.Request, tx pgx.Tx, id uuid.UUID, edit func(next *T) error, fields ...string) (T, map[string]any, error) {
	cur, err := s.locked(r, tx, id)
	if err != nil {
		return cur, nil, err
	}
	return s.Apply(r.Context(), tx, cur, edit, fields...)
}

// Preview runs Update's checks and edit on the locked row but stores nothing (dry run). Its result is the row as
// it would be written, with the current version.
func (s Rows[T]) Preview(r *http.Request, tx pgx.Tx, id uuid.UUID, edit func(next *T) error) (T, error) {
	cur, err := s.locked(r, tx, id)
	if err != nil {
		return cur, err
	}
	err = edit(&cur)
	return cur, err
}

// Apply is Update without the request: edit a copy of cur (already loaded, e.g. by an import in its commit
// transaction), and Store it when the diff is not empty. Store's version check still protects against a
// concurrent change since cur was read.
func (s Rows[T]) Apply(ctx context.Context, tx pgx.Tx, cur T, edit func(next *T) error, fields ...string) (T, map[string]any, error) {
	next := cur
	if err := edit(&next); err != nil {
		return cur, nil, err
	}
	diff := Diff(cur, next, fields...)
	if diff == nil {
		return cur, nil, nil
	}
	res, err := s.Store(ctx, tx, next)
	return res, diff, err
}

func (s Rows[T]) locked(r *http.Request, tx pgx.Tx, id uuid.UUID) (T, error) {
	cur, err := s.Lock(r.Context(), tx, id)
	if err == nil {
		err = etag.CheckIfMatch(r, s.Version(cur))
	}
	return cur, err
}
