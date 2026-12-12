// Package query parses URL filter and sort parameters into safe, parameterized PostgreSQL clauses (spec section 4 & 4.1).
// Column identifiers come exclusively from caller-defined Schema allowlists; all user values are bound as $N parameters.
package query

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

type FieldKind int

const (
	KindString FieldKind = iota
	KindInt
	KindBool
	KindUUID
	KindTime
)

type FieldSpec struct {
	Column  string    // trusted SQL column expression, e.g. "u.status"
	Kind    FieldKind // value type for parsing/validation
	Enum    []string  // optional allowlist of string values
	TimeCol bool      // enables <name>_after and <name>_before range filters
}

// ScopeQuery represents parsed `scope=<module>.<type>:<uuid>&recursive=true|false`.
type ScopeQuery struct {
	Module    string
	Type      string
	ID        uuid.UUID
	Recursive bool
}

// Schema defines the safe allowlist of filterable, sortable, and searchable SQL columns for an endpoint.
type Schema struct {
	Fields          map[string]FieldSpec // query param name -> trusted SQL column
	LabelColumn     string               // jsonb column for `label=k:v` / `label=k`
	AttrsColumn     string               // jsonb column for `attrs.<name>=v`
	AttrsFilterable map[string]bool      // allowlist of filterable dynamic attribute keys
	SearchColumns   []string             // columns matched by `q=...` (ILIKE)
	SortFields      map[string]string    // order_by field name -> trusted SQL column
	DefaultSort     []SortTerm           // fallback when order_by is omitted
	IDColumn        string               // deterministic tie-breaker column (defaults to "id")
	// ScopeSQL optionally converts a parsed scope filter into a parameterized SQL predicate.
	// argIndex is the next $N index; returns predicate SQL and args to append.
	ScopeSQL func(sq ScopeQuery, argIndex int) (string, []any, error)
}

type SortTerm struct {
	Field  string
	Column string
	Desc   bool
}

type Result struct {
	WhereSQL       string // conditions joined with AND (without leading "WHERE"); empty if none
	OrderBySQL     string // "col1 DESC, id ASC" (without leading "ORDER BY")
	Args           []any
	NextArg        int
	Sorts          []SortTerm
	Scope          *ScopeQuery
	FilterChecksum string // canonical SHA-256 hex digest for page_token binding
}

var (
	labelKeyRe   = regexp.MustCompile(`^[a-z0-9_.-]{1,63}$`)
	attrKeyRe    = regexp.MustCompile(`^[a-z0-9_.-]{1,63}$`)
	scopeModRe   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	scopeTypeRe  = regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`)
	reservedKeys = map[string]bool{
		"page_size": true, "page_token": true, "include_total": true, "include_hidden_count": true,
		"order_by": true, "fields": true, "expand": true,
		"label": true, "scope": true, "recursive": true, "q": true,
	}
)

// Parse parses URL query values according to s, starting SQL parameter placeholders at startArg (>= 1).
func (s Schema) Parse(vals url.Values, startArg int) (Result, error) {
	if startArg < 1 {
		startArg = 1
	}
	res := Result{NextArg: startArg}
	var conds []string
	addArg := func(v any) string {
		res.Args = append(res.Args, v)
		ph := fmt.Sprintf("$%d", res.NextArg)
		res.NextArg++
		return ph
	}

	// Deterministic traversal for stable SQL and checksum.
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var canon []string

	for _, k := range keys {
		rawVals := vals[k]
		if len(rawVals) == 0 {
			continue
		}
		switch {
		case reservedKeys[k]:
			// Handled explicitly below.
			continue

		case strings.HasPrefix(k, "attrs."):
			attrName := strings.TrimPrefix(k, "attrs.")
			if s.AttrsColumn == "" || !attrKeyRe.MatchString(attrName) || !s.AttrsFilterable[attrName] {
				return res, apierr.InvalidRequest(fmt.Sprintf("thuộc tính lọc %q không được hỗ trợ", k))
			}
			v := strings.TrimSpace(rawVals[len(rawVals)-1])
			if v == "" {
				continue
			}
			parts := splitNonEmpty(v)
			if len(parts) == 1 {
				kPh := addArg(attrName)
				vPh := addArg(parts[0])
				conds = append(conds, fmt.Sprintf("(%s->>%s) = %s", s.AttrsColumn, kPh, vPh))
			} else {
				kPh := addArg(attrName)
				vPh := addArg(parts)
				conds = append(conds, fmt.Sprintf("(%s->>%s) = ANY(%s)", s.AttrsColumn, kPh, vPh))
			}
			canon = append(canon, k+"="+strings.Join(parts, ","))

		case strings.HasSuffix(k, "_after") || strings.HasSuffix(k, "_before"):
			isAfter := strings.HasSuffix(k, "_after")
			base := strings.TrimSuffix(strings.TrimSuffix(k, "_after"), "_before")
			fs, ok := s.Fields[base]
			if !ok || (!fs.TimeCol && fs.Kind != KindTime) {
				return res, apierr.InvalidRequest(fmt.Sprintf("tham số lọc %q không được hỗ trợ", k))
			}
			raw := strings.TrimSpace(rawVals[len(rawVals)-1])
			if raw == "" {
				continue
			}
			t, err := time.Parse(time.RFC3339, raw)
			if err != nil {
				return res, apierr.InvalidRequest(fmt.Sprintf("%s phải theo định dạng RFC 3339", k))
			}
			ph := addArg(t.UTC())
			if isAfter {
				conds = append(conds, fmt.Sprintf("%s >= %s", fs.Column, ph))
			} else {
				conds = append(conds, fmt.Sprintf("%s < %s", fs.Column, ph))
			}
			canon = append(canon, k+"="+t.UTC().Format(time.RFC3339Nano))

		default:
			fs, ok := s.Fields[k]
			if !ok {
				return res, apierr.InvalidRequest(fmt.Sprintf("tham số lọc %q không được hỗ trợ", k))
			}
			raw := strings.TrimSpace(rawVals[len(rawVals)-1])
			if raw == "" {
				continue
			}
			parts := splitNonEmpty(raw)
			if len(parts) == 0 {
				continue
			}
			cond, err := buildFieldCond(fs, k, parts, addArg)
			if err != nil {
				return res, err
			}
			conds = append(conds, cond)
			canon = append(canon, k+"="+strings.Join(parts, ","))
		}
	}

	// Labels: label=key:value (AND), label=key (has key).
	if labels := vals["label"]; len(labels) > 0 {
		if s.LabelColumn == "" {
			return res, apierr.InvalidRequest("lọc theo nhãn không được hỗ trợ trên endpoint này")
		}
		sortedLabels := slices.Clone(labels)
		sort.Strings(sortedLabels)
		for _, entry := range sortedLabels {
			entry = strings.TrimSpace(entry)
			if entry == "" {
				continue
			}
			lk, lv, hasVal := strings.Cut(entry, ":")
			if !labelKeyRe.MatchString(lk) {
				return res, apierr.InvalidRequest(fmt.Sprintf("khoá nhãn %q không hợp lệ", lk))
			}
			if hasVal {
				if len(lv) > 255 {
					return res, apierr.InvalidRequest("giá trị nhãn tối đa 255 ký tự")
				}
				kPh := addArg(lk)
				vPh := addArg(lv)
				conds = append(conds, fmt.Sprintf("(%s->>%s) = %s", s.LabelColumn, kPh, vPh))
				canon = append(canon, "label="+lk+":"+lv)
			} else {
				kPh := addArg(lk)
				conds = append(conds, fmt.Sprintf("(%s ? %s)", s.LabelColumn, kPh))
				canon = append(canon, "label="+lk)
			}
		}
	}

	// Scope: scope=<module>.<type>:<uuid>&recursive=true|false.
	if rawScope := strings.TrimSpace(vals.Get("scope")); rawScope != "" {
		sq, err := parseScope(rawScope, vals.Get("recursive"))
		if err != nil {
			return res, err
		}
		res.Scope = &sq
		if s.ScopeSQL != nil {
			sqlPart, extraArgs, err := s.ScopeSQL(sq, res.NextArg)
			if err != nil {
				return res, err
			}
			if sqlPart != "" {
				conds = append(conds, "("+sqlPart+")")
				res.Args = append(res.Args, extraArgs...)
				res.NextArg += len(extraArgs)
			}
		}
		canon = append(canon, fmt.Sprintf("scope=%s.%s:%s&recursive=%t", sq.Module, sq.Type, sq.ID.String(), sq.Recursive))
	}

	// Free-text search: q (minimum 2 characters per spec 4.1).
	if rawQ := strings.TrimSpace(vals.Get("q")); rawQ != "" {
		if utf8.RuneCountInString(rawQ) < 2 {
			return res, apierr.InvalidRequest("tham số q cần tối thiểu 2 ký tự")
		}
		if len(s.SearchColumns) == 0 {
			return res, apierr.InvalidRequest("tìm kiếm tự do không được hỗ trợ trên endpoint này")
		}
		escaped := escapeLike(rawQ)
		ph := addArg("%" + escaped + "%")
		orParts := make([]string, 0, len(s.SearchColumns))
		for _, col := range s.SearchColumns {
			orParts = append(orParts, fmt.Sprintf("%s ILIKE %s ESCAPE '\\'", col, ph))
		}
		conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
		canon = append(canon, "q="+rawQ)
	}

	// Sorting: order_by=-updated_at,name; always append id tie-breaker.
	sorts, orderSQL, err := s.parseOrderBy(strings.TrimSpace(vals.Get("order_by")))
	if err != nil {
		return res, err
	}
	res.Sorts = sorts
	res.OrderBySQL = orderSQL
	if rawOrder := strings.TrimSpace(vals.Get("order_by")); rawOrder != "" {
		canon = append(canon, "order_by="+rawOrder)
	}

	res.WhereSQL = strings.Join(conds, " AND ")
	sort.Strings(canon)
	sum := sha256.Sum256([]byte(strings.Join(canon, "\n")))
	res.FilterChecksum = hex.EncodeToString(sum[:16])
	return res, nil
}

func (s Schema) parseOrderBy(raw string) ([]SortTerm, string, error) {
	idCol := s.IDColumn
	if idCol == "" {
		idCol = "id"
	}
	var terms []SortTerm
	if raw == "" {
		terms = slices.Clone(s.DefaultSort)
	} else {
		seen := map[string]bool{}
		for _, part := range strings.Split(raw, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			desc := false
			if strings.HasPrefix(part, "-") {
				desc = true
				part = strings.TrimPrefix(part, "-")
			} else if strings.HasPrefix(part, "+") {
				part = strings.TrimPrefix(part, "+")
			}
			col, ok := s.SortFields[part]
			if !ok {
				return nil, "", apierr.InvalidRequest(fmt.Sprintf("trường sắp xếp %q không được hỗ trợ", part))
			}
			if seen[part] {
				continue
			}
			seen[part] = true
			terms = append(terms, SortTerm{Field: part, Column: col, Desc: desc})
		}
	}
	hasID := false
	for _, t := range terms {
		if t.Column == idCol || t.Field == "id" {
			hasID = true
			break
		}
	}
	if !hasID {
		terms = append(terms, SortTerm{Field: "id", Column: idCol, Desc: false})
	}
	clauses := make([]string, 0, len(terms))
	for _, t := range terms {
		dir := "ASC"
		if t.Desc {
			dir = "DESC"
		}
		clauses = append(clauses, t.Column+" "+dir)
	}
	return terms, strings.Join(clauses, ", "), nil
}

func buildFieldCond(fs FieldSpec, name string, parts []string, addArg func(any) string) (string, error) {
	switch fs.Kind {
	case KindString:
		if len(fs.Enum) > 0 {
			for _, p := range parts {
				if !slices.Contains(fs.Enum, p) {
					return "", apierr.InvalidRequest(fmt.Sprintf("giá trị %q không hợp lệ cho %s", p, name))
				}
			}
		}
		if len(parts) == 1 {
			return fmt.Sprintf("%s = %s", fs.Column, addArg(parts[0])), nil
		}
		return fmt.Sprintf("%s = ANY(%s)", fs.Column, addArg(parts)), nil

	case KindInt:
		nums := make([]int64, 0, len(parts))
		for _, p := range parts {
			n, err := strconv.ParseInt(p, 10, 64)
			if err != nil {
				return "", apierr.InvalidRequest(fmt.Sprintf("%s phải là số nguyên", name))
			}
			nums = append(nums, n)
		}
		if len(nums) == 1 {
			return fmt.Sprintf("%s = %s", fs.Column, addArg(nums[0])), nil
		}
		return fmt.Sprintf("%s = ANY(%s)", fs.Column, addArg(nums)), nil

	case KindBool:
		if len(parts) != 1 {
			return "", apierr.InvalidRequest(fmt.Sprintf("%s phải là boolean", name))
		}
		b, err := strconv.ParseBool(parts[0])
		if err != nil {
			return "", apierr.InvalidRequest(fmt.Sprintf("%s phải là boolean", name))
		}
		return fmt.Sprintf("%s = %s", fs.Column, addArg(b)), nil

	case KindUUID:
		ids := make([]uuid.UUID, 0, len(parts))
		for _, p := range parts {
			id, err := uuid.Parse(p)
			if err != nil {
				return "", apierr.InvalidRequest(fmt.Sprintf("%s phải là UUID hợp lệ", name))
			}
			ids = append(ids, id)
		}
		if len(ids) == 1 {
			return fmt.Sprintf("%s = %s", fs.Column, addArg(ids[0])), nil
		}
		return fmt.Sprintf("%s = ANY(%s)", fs.Column, addArg(ids)), nil

	case KindTime:
		if len(parts) != 1 {
			return "", apierr.InvalidRequest(fmt.Sprintf("%s phải là thời điểm RFC 3339", name))
		}
		t, err := time.Parse(time.RFC3339, parts[0])
		if err != nil {
			return "", apierr.InvalidRequest(fmt.Sprintf("%s phải theo định dạng RFC 3339", name))
		}
		return fmt.Sprintf("%s = %s", fs.Column, addArg(t.UTC())), nil
	}
	return "", apierr.InvalidRequest("kiểu lọc không hợp lệ")
}

func parseScope(raw, rawRecursive string) (ScopeQuery, error) {
	var sq ScopeQuery
	sq.Recursive = true
	if strings.TrimSpace(rawRecursive) != "" {
		b, err := strconv.ParseBool(strings.TrimSpace(rawRecursive))
		if err != nil {
			return sq, apierr.InvalidRequest("recursive phải là boolean")
		}
		sq.Recursive = b
	}
	left, idStr, ok := strings.Cut(raw, ":")
	if !ok {
		return sq, apierr.InvalidRequest("scope phải có dạng <module>.<type>:<uuid>")
	}
	mod, typ, ok := strings.Cut(left, ".")
	if !ok || !scopeModRe.MatchString(mod) || !scopeTypeRe.MatchString(typ) {
		return sq, apierr.InvalidRequest("scope phải có dạng <module>.<type>:<uuid>")
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return sq, apierr.InvalidRequest("ID phạm vi không hợp lệ")
	}
	sq.Module = mod
	sq.Type = typ
	sq.ID = id
	return sq, nil
}

func splitNonEmpty(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if s := strings.TrimSpace(p); s != "" {
			out = append(out, s)
		}
	}
	return out
}

func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}

// KeysetCondition builds a parameterized keyset pagination predicate for sorts and cursor values
// (one value per SortTerm, including the trailing tie-breaker id). Supports mixed ASC/DESC directions.
func KeysetCondition(sorts []SortTerm, values []any, startArg int) (string, []any, int, error) {
	if len(sorts) == 0 || len(sorts) != len(values) {
		return "", nil, startArg, apierr.InvalidRequest("page_token không khớp thứ tự sắp xếp")
	}
	if startArg < 1 {
		startArg = 1
	}
	var args []any
	nextArg := startArg
	addArg := func(v any) string {
		args = append(args, v)
		ph := fmt.Sprintf("$%d", nextArg)
		nextArg++
		return ph
	}

	// Build disjunction: (c0 > $1) OR (c0 = $1 AND c1 < $2) OR ...
	// Reuse parameter placeholders for each sort column value.
	phs := make([]string, len(sorts))
	for i, v := range values {
		phs[i] = addArg(v)
	}
	branches := make([]string, 0, len(sorts))
	for i := range sorts {
		var parts []string
		for j := 0; j < i; j++ {
			parts = append(parts, fmt.Sprintf("%s = %s", sorts[j].Column, phs[j]))
		}
		op := ">"
		if sorts[i].Desc {
			op = "<"
		}
		parts = append(parts, fmt.Sprintf("%s %s %s", sorts[i].Column, op, phs[i]))
		branches = append(branches, "("+strings.Join(parts, " AND ")+")")
	}
	// Sargable bound on the leading column (c0 >= v / c0 <= v): lets Postgres start an index range scan at the cursor
	// instead of walking the index from its beginning and filtering the OR branches (deep pages stay O(page)).
	op := ">="
	if sorts[0].Desc {
		op = "<="
	}
	return "(" + sorts[0].Column + " " + op + " " + phs[0] + " AND (" + strings.Join(branches, " OR ") + "))", args, nextArg, nil
}
