// Package validate checks request structs declared with struct tags and reports the standard 422
// validation_failed problem (apierr.Validation), so handlers stop repeating trim/length/enum checks (L4).
//
//	type createBody struct {
//		Name   string            `json:"name" validate:"trim,runes=1..120"`
//		Kind   string            `json:"kind" validate:"oneof=server|database"`
//		Note   *string           `json:"note" validate:"trim,runes=..500" code:"invalid_format" msg:"Ghi chú tối đa 500 ký tự"`
//		Labels map[string]string `json:"labels" validate:"labels"`
//	}
//	if err := validate.Decode(r, &body); err != nil { httpx.Fail(w, r, err); return }
//
// Rules (comma separated, applied in order; a nil pointer skips every rule but required):
//
//	trim            strings.TrimSpace in place (string, *string)
//	required        non-empty string after trim / non-nil pointer, map or slice  -> required
//	runes=MIN..MAX  length in characters, either bound optional                   -> too_short / too_long
//	oneof=a|b|c     the string is one of the values                               -> not_in_enum
//	labels          label keys/values as httpx.ValidateLabels (map[string]string or map[string]*string; nil
//	                values, i.e. merge-patch deletions, are skipped)
//
// The field pointer is "/" + the json name. A `code` tag replaces the field's error code and a `msg` tag its
// message (not for labels, which report per key). Only exported top-level fields are checked; no new dependency.
// An invalid tag is a programming error: Fields panics (the recoverer answers 500), so test every route once.
package validate

import (
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
)

// Decode is httpx.Decode followed by Struct.
func Decode(r *http.Request, v any) error {
	if err := httpx.Decode(r, v); err != nil {
		return err
	}
	return Struct(v)
}

// DecodeMergePatch is httpx.DecodeMergePatch followed by Struct (absent fields are nil pointers and skipped).
func DecodeMergePatch(r *http.Request, v any) error {
	if err := httpx.DecodeMergePatch(r, v); err != nil {
		return err
	}
	return Struct(v)
}

// Struct checks *v against its validate tags: nil, or 422 validation_failed listing every failing field.
func Struct(v any) error {
	if errs := Fields(v); len(errs) > 0 {
		return apierr.Validation(errs...)
	}
	return nil
}

// Fields returns the field errors of *v without building the 422, so a handler can append its own checks (rules
// that depend on the caller, the database...) and answer one apierr.Validation with all of them. It panics when v
// is not a pointer to a struct or a tag is invalid: a programming error, like regexp.MustCompile, that the
// module's first test of the route reveals.
func Fields(v any) []apierr.FieldError {
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Struct {
		panic(fmt.Sprintf("validate: want a pointer to a struct, got %T", v))
	}
	rules, err := rulesOf(rv.Elem().Type())
	if err != nil {
		panic(err)
	}
	var out []apierr.FieldError
	for _, fr := range rules {
		out = append(out, fr.check(rv.Elem().Field(fr.index))...)
	}
	return out
}

// Columns keys field errors by column name for an import row plan (module.ImportRowPlan.Errors): "/name" ->
// "name". The result is never nil, so the caller can add its own entries.
func Columns(errs []apierr.FieldError) map[string]string {
	out := make(map[string]string, len(errs))
	for _, e := range errs {
		out[strings.TrimPrefix(e.Pointer, "/")] = e.Message
	}
	return out
}

type fieldRules struct {
	index     int
	pointer   string
	code, msg string
	trim      bool
	required  bool
	min, max  int // -1 = unbounded
	oneOf     []string
	labels    bool
}

var cache sync.Map // reflect.Type -> []fieldRules

func rulesOf(t reflect.Type) ([]fieldRules, error) {
	if c, ok := cache.Load(t); ok {
		return c.([]fieldRules), nil
	}
	var out []fieldRules
	for i := range t.NumField() {
		f := t.Field(i)
		tag, ok := f.Tag.Lookup("validate")
		if !ok || !f.IsExported() {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" {
			name = f.Name
		}
		fr := fieldRules{index: i, pointer: "/" + name, code: f.Tag.Get("code"), msg: f.Tag.Get("msg"), min: -1, max: -1}
		for _, rule := range strings.Split(tag, ",") {
			if err := fr.parse(strings.TrimSpace(rule), f.Type); err != nil {
				return nil, fmt.Errorf("validate: %s.%s: %w", t.Name(), f.Name, err)
			}
		}
		out = append(out, fr)
	}
	cache.Store(t, out)
	return out, nil
}

func isString(t reflect.Type) bool {
	return t.Kind() == reflect.String || (t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.String)
}

func (fr *fieldRules) parse(rule string, t reflect.Type) (err error) {
	key, arg, _ := strings.Cut(rule, "=")
	switch {
	case key == "":
	case key == "required":
		fr.required = true
	case key == "trim" && isString(t):
		fr.trim = true
	case key == "runes" && isString(t):
		lo, hi, ok := strings.Cut(arg, "..")
		if !ok {
			return fmt.Errorf("runes wants MIN..MAX, got %q", arg)
		}
		if lo != "" {
			if fr.min, err = strconv.Atoi(lo); err != nil {
				return err
			}
		}
		if hi != "" {
			fr.max, err = strconv.Atoi(hi)
		}
		return err
	case key == "oneof" && isString(t) && arg != "":
		fr.oneOf = strings.Split(arg, "|")
	case key == "labels" && t.Kind() == reflect.Map && t.Key().Kind() == reflect.String && isString(t.Elem()):
		fr.labels = true
	default:
		return fmt.Errorf("unknown rule %q for %s", rule, t)
	}
	return nil
}

func (fr fieldRules) fail(code, msg string) []apierr.FieldError {
	if fr.code != "" {
		code = fr.code
	}
	if fr.msg != "" {
		msg = fr.msg
	}
	return []apierr.FieldError{apierr.Field(fr.pointer, code, msg)}
}

func (fr fieldRules) check(v reflect.Value) []apierr.FieldError {
	if fr.labels {
		return labelErrors(v)
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			if fr.required {
				return fr.fail(apierr.FieldRequired, "Required field")
			}
			return nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.String {
		if fr.required && v.IsZero() {
			return fr.fail(apierr.FieldRequired, "Required field")
		}
		return nil
	}
	s := v.String()
	if fr.trim {
		s = strings.TrimSpace(s)
		v.SetString(s)
	}
	n := utf8.RuneCountInString(s)
	switch {
	case fr.required && s == "":
		return fr.fail(apierr.FieldRequired, "Required field")
	case fr.min >= 0 && n < fr.min:
		return fr.fail(apierr.FieldTooShort, fmt.Sprintf("At least %d characters", fr.min))
	case fr.max >= 0 && n > fr.max:
		return fr.fail(apierr.FieldTooLong, fmt.Sprintf("At most %d characters", fr.max))
	case fr.oneOf != nil && !slices.Contains(fr.oneOf, s):
		return fr.fail(apierr.FieldNotInEnum, "Invalid value")
	}
	return nil
}

// labelErrors applies httpx.ValidateLabels to a map[string]string or the non-nil values of a map[string]*string.
func labelErrors(v reflect.Value) []apierr.FieldError {
	m := make(map[string]string, v.Len())
	for it := v.MapRange(); it.Next(); {
		val := it.Value()
		if val.Kind() == reflect.Pointer {
			if val.IsNil() {
				continue
			}
			val = val.Elem()
		}
		m[it.Key().String()] = val.String()
	}
	if e, ok := apierr.As(httpx.ValidateLabels(m)); ok {
		return e.Fields
	}
	return nil
}
