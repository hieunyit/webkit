package backend

// Custom fields of DX fixture (generated from --fields), stored in the jsonb column attributes. The OpenAPI schemas
// DxfixAttributes and DxfixAttributesPatch say the same: change both together.

import (
	"encoding/json"
	"sort"

	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

// requiredAttributes must be present on every record.
var requiredAttributes = []string{}

// validateAttribute checks one value. known is false for a name that is not a field.
func validateAttribute(string, json.RawMessage) (known, valid bool) {
	return false, false // no custom field yet (webkit-plugin new --crud --fields)
}

// attributeErrors returns the problems of a complete attributes object (sorted, for a stable 422).
func attributeErrors(attrs map[string]json.RawMessage) []apierr.FieldError {
	var errs []apierr.FieldError
	for name, raw := range attrs {
		known, valid := validateAttribute(name, raw)
		if !known {
			errs = append(errs, apierr.Field("/attributes/"+name, "invalid_format", "Unknown field"))
		} else if !valid {
			errs = append(errs, apierr.Field("/attributes/"+name, "invalid_format", "Invalid value"))
		}
	}
	for _, name := range requiredAttributes {
		if _, ok := attrs[name]; !ok {
			errs = append(errs, apierr.Field("/attributes/"+name, "required", "This field is required"))
		}
	}
	sort.Slice(errs, func(i, j int) bool { return errs[i].Pointer < errs[j].Pointer })
	return errs
}
