package me

import (
	"encoding/json"
	"fmt"
	"github.com/google/uuid"
	"regexp"
	"slices"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

func validateHiddenReports(v any) error {
	if v == nil {
		return nil
	}
	items, ok := v.([]any)
	if !ok || len(items) > 100 {
		return apierr.Validation(apierr.Field("/hidden_reports", "invalid_format", "hidden_reports must be an array of at most 100 report IDs"))
	}
	seen := make(map[uuid.UUID]struct{}, len(items))
	for i, raw := range items {
		text, ok := raw.(string)
		id, err := uuid.Parse(text)
		if !ok || err != nil || id == uuid.Nil {
			return apierr.Validation(apierr.Field(fmt.Sprintf("/hidden_reports/%d", i), "invalid_format", "report ID must be a UUID"))
		}
		if _, ok := seen[id]; ok {
			return apierr.Validation(apierr.Field(fmt.Sprintf("/hidden_reports/%d", i), "invalid_format", "report IDs must be unique"))
		}
		seen[id] = struct{}{}
	}
	return nil
}

// Limits of preferences.table_layouts (J1): the per-user, per-table layout of data tables (visible columns in
// order, widths, pinned columns, hidden columns), saved with PATCH /me/preferences. Mirrors TableLayoutConfig in the OpenAPI spec.
const (
	maxTableLayouts      = 50
	maxTableLayoutCols   = 100
	maxTableLayoutsBytes = 32 << 10
	minColumnWidth       = 40
	maxColumnWidth       = 2000
)

var (
	tableKeyRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.:-]{0,99}$`)
	columnIDRe = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
)

// validateTableLayouts checks the merged table_layouts value (nil/absent is fine) and returns 422 field errors
// pointing into /table_layouts, or 413 payload_too_large past maxTableLayoutsBytes.
func validateTableLayouts(v any) error {
	if v == nil {
		return nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return apierr.Validation(apierr.Field("/table_layouts", apierr.FieldInvalidFormat, "table_layouts must be an object"))
	}
	b, err := json.Marshal(m)
	if err != nil {
		return apierr.Internal(err)
	}
	if len(b) > maxTableLayoutsBytes {
		return apierr.PayloadTooLarge().WithDetail(fmt.Sprintf("table_layouts must be at most %d KB", maxTableLayoutsBytes>>10))
	}
	if len(m) > maxTableLayouts {
		return apierr.Validation(apierr.Field("/table_layouts", apierr.FieldOutOfRange, fmt.Sprintf("At most %d tables", maxTableLayouts)))
	}
	var fe []apierr.FieldError
	for key, raw := range m {
		p := "/table_layouts/" + key
		if !tableKeyRe.MatchString(key) {
			fe = append(fe, apierr.Field("/table_layouts", apierr.FieldInvalidFormat, "Invalid table key")) // key not echoed
			continue
		}
		fe = append(fe, validateTableLayout(p, raw)...)
	}
	if len(fe) > 0 {
		return apierr.Validation(fe...)
	}
	return nil
}

func validateTableLayout(p string, raw any) []apierr.FieldError {
	l, ok := raw.(map[string]any)
	if !ok {
		return []apierr.FieldError{apierr.Field(p, apierr.FieldInvalidFormat, "Table layout must be an object")}
	}
	var fe []apierr.FieldError
	for k := range l {
		if k != "columns" && k != "widths" && k != "pinned" && k != "hidden" {
			fe = append(fe, apierr.Field(p+"/"+k, apierr.FieldUnknownField, "Unsupported field"))
		}
	}
	if _, ok := l["columns"]; !ok {
		fe = append(fe, apierr.Field(p+"/columns", apierr.FieldRequired, "columns is required"))
	}
	for _, f := range []string{"columns", "pinned", "hidden"} {
		if v, ok := l[f]; ok {
			fe = append(fe, validateColumnList(p+"/"+f, v)...)
		}
	}
	cols, _ := l["columns"].([]any)
	for _, f := range []string{"pinned", "hidden"} { // subsets of columns
		sub, _ := l[f].([]any)
		for i, c := range sub {
			if !slices.Contains(cols, c) {
				fe = append(fe, apierr.Field(fmt.Sprintf("%s/%s/%d", p, f, i), apierr.FieldNotFoundReference, "Column must be listed in columns"))
			}
		}
	}
	if v, ok := l["widths"]; ok {
		w, ok := v.(map[string]any)
		switch {
		case !ok:
			fe = append(fe, apierr.Field(p+"/widths", apierr.FieldInvalidFormat, "widths must be an object"))
		case len(w) > maxTableLayoutCols:
			fe = append(fe, apierr.Field(p+"/widths", apierr.FieldOutOfRange, fmt.Sprintf("At most %d columns", maxTableLayoutCols)))
		default:
			for col, n := range w {
				f, isNum := n.(float64)
				if !columnIDRe.MatchString(col) {
					fe = append(fe, apierr.Field(p+"/widths", apierr.FieldInvalidFormat, "Invalid column id")) // col not echoed
				} else if !isNum || f != float64(int64(f)) || f < minColumnWidth || f > maxColumnWidth {
					fe = append(fe, apierr.Field(p+"/widths/"+col, apierr.FieldOutOfRange,
						fmt.Sprintf("Width must be an integer %d-%d", minColumnWidth, maxColumnWidth)))
				}
			}
		}
	}
	return fe
}

func validateColumnList(p string, v any) []apierr.FieldError {
	cols, ok := v.([]any)
	if !ok {
		return []apierr.FieldError{apierr.Field(p, apierr.FieldInvalidFormat, "Must be an array of column ids")}
	}
	if len(cols) > maxTableLayoutCols {
		return []apierr.FieldError{apierr.Field(p, apierr.FieldOutOfRange, fmt.Sprintf("At most %d columns", maxTableLayoutCols))}
	}
	seen := map[string]bool{}
	for i, c := range cols {
		s, ok := c.(string)
		if !ok || !columnIDRe.MatchString(s) {
			return []apierr.FieldError{apierr.Field(fmt.Sprintf("%s/%d", p, i), apierr.FieldInvalidFormat, "Invalid column id")}
		}
		if seen[s] {
			return []apierr.FieldError{apierr.Field(fmt.Sprintf("%s/%d", p, i), apierr.FieldDuplicate, "Duplicate column id")}
		}
		seen[s] = true
	}
	return nil
}
