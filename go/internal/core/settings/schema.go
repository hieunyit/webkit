package settings

import (
	"encoding/json"
	"fmt"
	"math"
	"net/mail"
	"regexp"
	"sync"
	"unicode/utf8"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// validateAgainstSchema validates a decoded JSON value against a subset of JSON Schema Draft 2020-12: type, enum,
// minLength/maxLength, pattern, format (email), minimum/maximum, required, properties, additionalProperties (false)
// and anyOf. Keywords outside this subset are ignored.
func validateAgainstSchema(pointer string, schemaBytes []byte, val any) []apierr.FieldError {
	if len(schemaBytes) == 0 {
		return nil
	}
	var sch map[string]any
	if err := json.Unmarshal(schemaBytes, &sch); err != nil {
		return nil
	}
	return validateNode(pointer, sch, val)
}

func validateNode(ptr string, sch map[string]any, val any) []apierr.FieldError {
	var errs []apierr.FieldError
	if alts, ok := sch["anyOf"].([]any); ok && len(alts) > 0 {
		best := []apierr.FieldError{apierr.Field(ptr, "invalid_format", "giá trị không hợp lệ")}
		preferred := false
		for _, a := range alts {
			sub, _ := a.(map[string]any)
			e := validateNode(ptr, sub, val)
			if len(e) == 0 {
				best = nil
				break
			}
			// Prefer the alternative failing on something other than length (e.g. "email không hợp lệ" over the
			// "tối đa 0 ký tự" of the empty-string alternative).
			if !preferred && e[0].Code != "too_long" && e[0].Code != "too_short" {
				best, preferred = e, true
			}
		}
		if best != nil {
			return best
		}
	}
	if t, ok := sch["type"].(string); ok {
		if !matchesType(t, val) {
			return []apierr.FieldError{apierr.Field(ptr, "invalid_format", "kiểu dữ liệu phải là "+t)}
		}
	}
	if enumList, ok := sch["enum"].([]any); ok {
		found := false
		for _, item := range enumList {
			if fmt.Sprint(item) == fmt.Sprint(val) {
				found = true
				break
			}
		}
		if !found {
			errs = append(errs, apierr.Field(ptr, "not_in_enum", "giá trị không nằm trong danh sách cho phép"))
		}
	}
	switch v := val.(type) {
	case string:
		n := utf8.RuneCountInString(v)
		if mn, ok := asFloat(sch["minLength"]); ok && float64(n) < mn {
			errs = append(errs, apierr.Field(ptr, "too_short", fmt.Sprintf("tối thiểu %.0f ký tự", mn)))
		}
		if mx, ok := asFloat(sch["maxLength"]); ok && float64(n) > mx {
			errs = append(errs, apierr.Field(ptr, "too_long", fmt.Sprintf("tối đa %.0f ký tự", mx)))
		}
		if p, ok := sch["pattern"].(string); ok {
			if re := compilePattern(p); re != nil && !re.MatchString(v) {
				errs = append(errs, apierr.Field(ptr, "invalid_format", "giá trị không đúng định dạng"))
			}
		}
		if f, _ := sch["format"].(string); f == "email" && !isEmail(v) {
			errs = append(errs, apierr.Field(ptr, "invalid_format", "email không hợp lệ"))
		}
	case float64:
		if mn, ok := asFloat(sch["minimum"]); ok && v < mn {
			errs = append(errs, apierr.Field(ptr, "out_of_range", fmt.Sprintf("phải >= %v", mn)))
		}
		if mx, ok := asFloat(sch["maximum"]); ok && v > mx {
			errs = append(errs, apierr.Field(ptr, "out_of_range", fmt.Sprintf("phải <= %v", mx)))
		}
	case map[string]any:
		if reqList, ok := sch["required"].([]any); ok {
			for _, rk := range reqList {
				key, _ := rk.(string)
				if _, exists := v[key]; !exists {
					errs = append(errs, apierr.Field(ptr+"/"+key, "required", "trường bắt buộc"))
				}
			}
		}
		props, _ := sch["properties"].(map[string]any)
		disallowExtra := false
		if ap, ok := sch["additionalProperties"].(bool); ok && !ap {
			disallowExtra = true
		}
		for k, child := range v {
			if props != nil {
				if sub, ok := props[k].(map[string]any); ok {
					errs = append(errs, validateNode(ptr+"/"+k, sub, child)...)
					continue
				}
			}
			if disallowExtra {
				errs = append(errs, apierr.Field(ptr+"/"+k, "unknown_field", "trường không được hỗ trợ"))
			}
		}
	}
	return errs
}

func matchesType(want string, val any) bool {
	switch want {
	case "object":
		_, ok := val.(map[string]any)
		return ok
	case "array":
		_, ok := val.([]any)
		return ok
	case "string":
		_, ok := val.(string)
		return ok
	case "boolean":
		_, ok := val.(bool)
		return ok
	case "number":
		_, ok := val.(float64)
		return ok
	case "integer":
		f, ok := val.(float64)
		return ok && math.Trunc(f) == f
	default:
		return true
	}
}

func asFloat(v any) (float64, bool) {
	f, ok := v.(float64)
	return f, ok
}

var patterns sync.Map // pattern -> *regexp.Regexp (nil when it does not compile)

func compilePattern(p string) *regexp.Regexp {
	if v, ok := patterns.Load(p); ok {
		re, _ := v.(*regexp.Regexp)
		return re
	}
	re, err := regexp.Compile(p)
	if err != nil {
		re = nil
	}
	patterns.Store(p, re)
	return re
}

// isEmail accepts a bare addr-spec (no display name, no surrounding spaces), as format: email of the OpenAPI spec.
func isEmail(s string) bool {
	a, err := mail.ParseAddress(s)
	return err == nil && a.Name == "" && a.Address == s
}
