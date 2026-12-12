package pagination

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/internal/platform/listrows"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/query"
)

// Module list endpoints without hand-rolled cursors (L1, review D1). A list handler is:
//
//	parse (page_size, page_token, order_by, filters from a query.Schema allowlist)
//	-> add the module's own conditions (scope filter...)
//	-> run the query with l.Where() / l.OrderBy() / l.Limit()
//	-> ListPage: trim the extra row, sign next_page_token with Deps.Pages, set total_size.
//
// ServeList wraps the whole sequence. Sort columns must be NOT NULL and the schema's IDColumn is the tie-breaker.

// KeysetCodec implements module.PageCodec with one HMAC key (see EncodeKeyset); the app gives every module one
// derived from WEBKIT_KEYS_PAGE_TOKEN and the module name (KeyFor).
type KeysetCodec struct{ key []byte }

// NewKeysetCodec returns a codec signing with key.
func NewKeysetCodec(key []byte) *KeysetCodec { return &KeysetCodec{key: key} }

// EncodeCursor implements module.PageCodec.
func (c *KeysetCodec) EncodeCursor(filterHash string, keys []*string) string {
	return EncodeKeyset(c.key, filterHash, keys)
}

// DecodeCursor implements module.PageCodec.
func (c *KeysetCodec) DecodeCursor(tok, filterHash string, n int) ([]*string, error) {
	return DecodeKeyset(c.key, tok, filterHash, n)
}

// List is a parsed list request: standard paging parameters plus the filter/sort parsed from a query.Schema.
type List struct {
	PageSize     int
	IncludeTotal bool
	// IncludeHiddenCount is include_hidden_count=true: RunList then sets Page.HiddenCount (see HiddenWhere).
	IncludeHiddenCount bool
	Fields             []string
	Expand             []string
	Query              query.Result // parsed filters and sort (Query.Sorts ends with the id tie-breaker)

	codec module.PageCodec
	conds []string
	args  []any
	after []*string
	// scopeIdx are the indexes in conds of the permission-scope conditions (AndScope, AndScopeCond); noScope is
	// set when the caller holds no scope at all (AndScope with an empty set).
	scopeIdx []int
	noScope  bool
}

// ParseList parses page_size, page_token, include_total, fields, expand, order_by and the schema's filters.
// A page_token that is tampered with, or replayed with other filters or another order_by, is 400 invalid_request.
func ParseList(r *http.Request, codec module.PageCodec, s query.Schema) (*List, error) {
	if codec == nil {
		return nil, apierr.Internal(errors.New("pagination: no page codec (module.Deps.Pages is set by the app in Init)"))
	}
	pr, err := ParseRequest(r, MaxPageSize)
	if err != nil {
		return nil, err
	}
	q, err := s.Parse(r.URL.Query(), 1)
	if err != nil {
		return nil, err
	}
	after, err := codec.DecodeCursor(pr.PageToken, q.FilterChecksum, len(q.Sorts))
	if err != nil {
		return nil, err
	}
	l := &List{PageSize: pr.PageSize, IncludeTotal: pr.IncludeTotal, IncludeHiddenCount: pr.IncludeHiddenCount, Fields: pr.Fields, Expand: pr.Expand, Query: q,
		codec: codec, args: append([]any(nil), q.Args...), after: after}
	if q.WhereSQL != "" {
		l.conds = append(l.conds, q.WhereSQL)
	}
	return l, nil
}

// NextArg is the number of the next SQL placeholder ($n) to use in a condition passed to And.
func (l *List) NextArg() int { return len(l.args) + 1 }

// Arg registers a bind value and returns its placeholder ("$n").
func (l *List) Arg(v any) string {
	l.args = append(l.args, v)
	return fmt.Sprintf("$%d", len(l.args))
}

// And adds a condition. Its placeholders must be numbered from NextArg() (read before the call), in the order of
// args; e.g. l.And(provider.Condition("r.scope_id", ids, l.NextArg())). An empty cond is ignored.
func (l *List) And(cond string, args ...any) {
	if strings.TrimSpace(cond) == "" {
		return
	}
	l.conds = append(l.conds, "("+cond+")")
	l.args = append(l.args, args...)
}

// AndScope narrows rows to a ScopeSet (Authz.ScopeFilter): nothing for All, FALSE for no scope, else column = ANY.
// The condition is a scope condition: rows it removes are counted by HiddenWhere (hidden_count).
func (l *List) AndScope(set module.ScopeSet, column string) {
	switch {
	case set.All:
	case len(set.IDs) == 0:
		l.noScope = true
		l.And("FALSE")
	default:
		l.AndScopeCond(column+" = ANY("+l.placeholder()+")", set.IDs)
	}
}

// AndScopeCond is And for a permission-scope condition built by the module itself, e.g.
// l.AndScopeCond(provider.Condition("r.scope_id", ids, l.NextArg())). Rows it removes are counted by HiddenWhere
// (hidden_count) instead of being treated as filtered out by the caller's own filters.
func (l *List) AndScopeCond(cond string, args ...any) {
	if strings.TrimSpace(cond) == "" {
		return
	}
	l.And(cond, args...)
	l.scopeIdx = append(l.scopeIdx, len(l.conds)-1)
}

// HiddenWhere is the WHERE body and args of the hidden_count query (M4, RBAC-06/SEC-09): every non-scope condition
// (the caller's filters and the module's own conditions) AND NOT (all scope conditions), so the same count query as
// total_size counts the rows that match the filter but lie outside the caller's scope. It returns where "" when no
// scope condition was added (nothing is hidden: hidden_count is 0), and ok false when the caller holds no scope at
// all on the collection: then no count may be revealed.
func (l *List) HiddenWhere() (where string, args []any, ok bool) {
	if l.noScope {
		return "", nil, false
	}
	if len(l.scopeIdx) == 0 {
		return "", nil, true
	}
	var plain, scope []string
	for i, c := range l.conds {
		if slices.Contains(l.scopeIdx, i) {
			scope = append(scope, c)
		} else {
			plain = append(plain, c)
		}
	}
	plain = append(plain, "NOT COALESCE("+strings.Join(scope, " AND ")+", FALSE)")
	return strings.Join(plain, " AND "), l.args, true
}

func (l *List) placeholder() string { return fmt.Sprintf("$%d", len(l.args)+1) }

// CountWhere is the WHERE body (no "WHERE") and args for total_size: every condition but the page cursor.
func (l *List) CountWhere() (string, []any) {
	if len(l.conds) == 0 {
		return "TRUE", l.args
	}
	return strings.Join(l.conds, " AND "), l.args
}

// Where is the WHERE body and args of the page query: CountWhere plus "after the cursor row" on later pages.
func (l *List) Where() (string, []any, error) {
	where, args := l.CountWhere()
	if l.after == nil {
		return where, args, nil
	}
	vals := make([]any, len(l.after))
	for i, v := range l.after {
		if v == nil {
			return "", nil, apierr.InvalidRequest("Invalid page_token")
		}
		vals[i] = *v
	}
	cond, kargs, _, err := query.KeysetCondition(l.Query.Sorts, vals, len(args)+1)
	if err != nil {
		return "", nil, err
	}
	return where + " AND " + cond, append(append([]any(nil), args...), kargs...), nil
}

// OrderBy is the ORDER BY body.
func (l *List) OrderBy() string { return l.Query.OrderBySQL }

// Limit is the LIMIT to fetch: PageSize+1 (the extra row tells whether a next page exists).
func (l *List) Limit() int { return l.PageSize + 1 }

// ListPage trims items (fetched with l.Limit()) to the page and signs next_page_token from the last row's sort
// keys, read with keyOf(item, sortField) for every field of l.Query.Sorts (including the id tie-breaker). total is
// set as total_size (pass nil unless l.IncludeTotal).
func ListPage[T any](l *List, items []T, keyOf func(item T, field string) any, total *int64) Page[T] {
	next := ""
	if len(items) > l.PageSize {
		items = items[:l.PageSize]
		last := items[len(items)-1]
		keys := make([]*string, len(l.Query.Sorts))
		for i, s := range l.Query.Sorts {
			keys[i] = cursorText(keyOf(last, s.Field))
		}
		next = l.codec.EncodeCursor(l.Query.FilterChecksum, keys)
	}
	return NewPage(items, next, total)
}

// cursorText renders a sort-key value as the text Postgres parses back for the column type.
func cursorText(v any) *string {
	var s string
	switch t := v.(type) {
	case nil:
		return nil
	case *string:
		return t
	case string:
		s = t
	case time.Time:
		s = t.UTC().Format(time.RFC3339Nano)
	case *time.Time:
		if t == nil {
			return nil
		}
		s = t.UTC().Format(time.RFC3339Nano)
	case fmt.Stringer:
		s = t.String()
	default:
		s = fmt.Sprint(v)
	}
	return &s
}

// ListSource is what ServeList needs from a module.
type ListSource[T any] struct {
	// Prepare (optional) adds the module's own conditions, e.g. l.AndScope(set, "r.scope_id").
	Prepare func(ctx context.Context, l *List) error
	// Fetch runs "SELECT ... WHERE <where> ORDER BY <orderBy> LIMIT <limit>" with args.
	Fetch func(ctx context.Context, where string, args []any, orderBy string, limit int) ([]T, error)
	// Count (optional) runs "SELECT count(*) ... WHERE <where>" for include_total=true, and for
	// include_hidden_count=true with List.HiddenWhere (rows outside the caller's scope; needs AndScope/AndScopeCond).
	Count func(ctx context.Context, where string, args []any) (int64, error)
	// Key returns the sort-key value of item for a sort field of the schema (time.Time, uuid, string, number).
	// Nil (L4) reads it by reflection: the struct field (embedded structs included) whose `db` tag, else `json`
	// tag, equals the sort column without its table alias ("r.created_at" -> created_at). RunList answers 500
	// before querying when a sort column of the request has no such field.
	Key func(item T, field string) any
	// Expand (L4, optional) maps each supported ?expand= value to a hook that enriches the fetched page in place.
	// When set, RunList answers 400 invalid_request for any other expand value before querying, then runs the
	// hooks of the requested values on the page. Nil keeps the old behaviour (expand is parsed, not enforced).
	Expand map[string]func(ctx context.Context, items []T) error
	// Fields (A50, optional) allowlists ?fields= (JSON member names, dotted paths, "name.*"; see ServeOne). When
	// set, RunList answers 400 invalid_request for any other field before querying and ServeList returns only the
	// requested members of each item (id always, plus the expanded ones). Nil keeps the old behaviour.
	Fields []string
}

// RunList executes a ListSource for the request and returns the page (errors are problem+json ready).
func RunList[T any](r *http.Request, codec module.PageCodec, s query.Schema, src ListSource[T]) (Page[T], *List, error) {
	ctx := r.Context()
	l, err := ParseList(r, codec, s)
	if err != nil {
		return Page[T]{}, nil, err
	}
	if err := checkExpand(l.Expand, src.Expand != nil, func(e string) bool { return src.Expand[e] != nil }); err != nil {
		return Page[T]{}, l, err
	}
	if err := CheckFields(l.Fields, src.Fields); err != nil {
		return Page[T]{}, l, err
	}
	key := src.Key
	if key == nil {
		if key, err = RowKey[T](l.Query.Sorts); err != nil {
			return Page[T]{}, l, apierr.Internal(err)
		}
	}
	if src.Prepare != nil {
		if err := src.Prepare(ctx, l); err != nil {
			return Page[T]{}, l, err
		}
	}
	where, args, err := l.Where()
	if err != nil {
		return Page[T]{}, l, err
	}
	items, err := src.Fetch(ctx, where, args, l.OrderBy(), l.Limit())
	if err != nil {
		return Page[T]{}, l, err
	}
	var total *int64
	if l.IncludeTotal && src.Count != nil {
		// Q1: a first page that holds the whole result is the exact total; count(*) only runs past one page.
		n := int64(len(items))
		if len(l.after) > 0 || len(items) > l.PageSize {
			cw, ca := l.CountWhere()
			if n, err = src.Count(ctx, cw, ca); err != nil {
				return Page[T]{}, l, err
			}
		}
		total = &n
	}
	page := ListPage(l, items, key, total)
	if l.IncludeHiddenCount && src.Count != nil {
		hidden, err := countHidden(ctx, l, src.Count)
		if err != nil {
			return Page[T]{}, l, err
		}
		page.HiddenCount = hidden
	}
	for i, e := range l.Expand {
		if hook := src.Expand[e]; hook != nil && len(page.Items) > 0 && !slices.Contains(l.Expand[:i], e) {
			if err := hook(ctx, page.Items); err != nil {
				return Page[T]{}, l, err
			}
		}
	}
	return page, l, nil
}

// countHidden runs the hidden_count query of l with count; nil when the caller holds no scope (nothing revealed),
// 0 without a query when no scope condition narrows the list (e.g. super admin, ScopeSet.All).
func countHidden(ctx context.Context, l *List, count func(context.Context, string, []any) (int64, error)) (*int64, error) {
	hw, ha, ok := l.HiddenWhere()
	if !ok {
		return nil, nil
	}
	var n int64
	if hw != "" {
		var err error
		if n, err = count(ctx, hw, ha); err != nil {
			return nil, err
		}
	}
	return &n, nil
}

// RowKey returns a ListSource.Key reading each sort term's column from T by reflection: the field whose `db` tag
// (else `json` tag) equals the column name without its table alias, searched in T and its embedded structs (L4).
// It fails when a column has no field, so a schema/struct mismatch shows up as an error, not a broken cursor.
func RowKey[T any](sorts []query.SortTerm) (func(item T, field string) any, error) {
	t := reflect.TypeFor[T]()
	idx := make(map[string][]int, len(sorts))
	for _, s := range sorts {
		col := s.Column[strings.LastIndex(s.Column, ".")+1:]
		path := fieldByTag(t, col)
		if path == nil {
			return nil, fmt.Errorf("pagination: %s has no field tagged %q for sort %q", t, col, s.Field)
		}
		idx[s.Field] = path
	}
	return func(item T, field string) any {
		if p, ok := idx[field]; ok {
			return reflect.ValueOf(item).FieldByIndex(p).Interface()
		}
		return nil
	}, nil
}

// fieldByTag is the index path of the exported field of struct t tagged db:"col" (else json:"col"), breadth-first
// through embedded structs.
func fieldByTag(t reflect.Type, col string) []int {
	if t.Kind() != reflect.Struct {
		return nil
	}
	for _, tag := range []string{"db", "json"} {
		for i := range t.NumField() {
			f := t.Field(i)
			if name, _, _ := strings.Cut(f.Tag.Get(tag), ","); f.IsExported() && name == col {
				return []int{i}
			}
		}
	}
	for i := range t.NumField() {
		if f := t.Field(i); f.Anonymous {
			if p := fieldByTag(f.Type, col); p != nil {
				return append([]int{i}, p...)
			}
		}
	}
	return nil
}

// ServeList is RunList plus the 200 JSON response or the problem+json error.
func ServeList[T any](w http.ResponseWriter, r *http.Request, codec module.PageCodec, s query.Schema, src ListSource[T]) {
	pg, l, err := RunList(r, codec, s, src)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	listrows.Report(r.Context(), len(pg.Items)) // PLT-06/A64: the bulk-read alert counts rows returned, not page_size
	if enforced := src.Fields != nil; enforced && len(l.Fields) > 0 {
		pp, err := projectPage(pg, l.Fields, l.Expand)
		if err != nil {
			httpx.Fail(w, r, apierr.Internal(err))
			return
		}
		httpx.JSON(w, http.StatusOK, pp)
		return
	}
	httpx.JSON(w, http.StatusOK, pg)
}
