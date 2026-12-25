package pagination

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
)

// Keyset paging: the page token carries the sort-key values of the last returned row (the last column must be a
// unique id), signed with HMAC and bound to a checksum of the active filter (spec section 4). The SQL then seeks past
// that row with a row comparison instead of OFFSET, so deep pages cost the same as the first.

// SortCol is one ORDER BY column of a keyset-paged query.
type SortCol struct {
	Expr     string // SQL expression, e.g. "u.created_at"
	Type     string // SQL type the token value is cast back to, e.g. "timestamptz", "text", "uuid"
	Desc     bool
	Nullable bool // NULLS LAST in both directions
}

// OrderBy renders the ORDER BY list.
func OrderBy(cols []SortCol) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		p := c.Expr
		if c.Desc {
			p += " DESC"
		} else {
			p += " ASC"
		}
		if c.Nullable {
			p += " NULLS LAST"
		}
		parts[i] = p
	}
	return strings.Join(parts, ", ")
}

// SelectKeys renders the extra select-list expressions (leading comma) that read the sort-key values as text.
func SelectKeys(cols []SortCol) string {
	var b strings.Builder
	for _, c := range cols {
		b.WriteString(", (" + c.Expr + ")::text")
	}
	return b.String()
}

type keysetCursor struct {
	Vals   []*string `json:"k"`
	Filter string    `json:"f"`
}

// EncodeKeyset signs a page token for the sort-key values vals of the last row of a page.
func EncodeKeyset(key []byte, fhash string, vals []*string) string {
	b, _ := json.Marshal(keysetCursor{Vals: vals, Filter: fhash})
	mac := hmac.New(sha256.New, key)
	mac.Write(b)
	return base64.RawURLEncoding.EncodeToString(b) + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// DecodeKeyset verifies tok and returns its key values (nil for an empty token); n is the expected column count.
func DecodeKeyset(key []byte, tok, wantFilter string, n int) ([]*string, error) {
	if tok == "" {
		return nil, nil
	}
	p, sig, ok := strings.Cut(tok, ".")
	if !ok {
		return nil, apierr.InvalidRequest("Invalid page_token")
	}
	raw, err1 := base64.RawURLEncoding.DecodeString(p)
	wantSig, err2 := base64.RawURLEncoding.DecodeString(sig)
	if err1 != nil || err2 != nil {
		return nil, apierr.InvalidRequest("Invalid page_token")
	}
	mac := hmac.New(sha256.New, key)
	mac.Write(raw)
	if !hmac.Equal(mac.Sum(nil), wantSig) {
		return nil, apierr.InvalidRequest("Invalid page_token")
	}
	var c keysetCursor
	if err := json.Unmarshal(raw, &c); err != nil || len(c.Vals) != n || c.Filter != wantFilter {
		return nil, apierr.InvalidRequest("page_token does not match the filter")
	}
	return c.Vals, nil
}

// KeysetParams parses page_size (default 50; the default and an explicit value are clamped to the page_size ceiling), page_token and include_total.
func KeysetParams(r *http.Request, key []byte, fhash string, ncols int) (limit int, after []*string, includeTotal bool, err error) {
	q := r.URL.Query()
	limit = defaultPageSize()
	if ps := q.Get("page_size"); ps != "" {
		n, e := strconv.Atoi(ps)
		if e != nil || n <= 0 {
			return 0, nil, false, apierr.InvalidRequest("page_size must be a positive integer")
		}
		if m := EffectiveMaxPageSize(); n > m {
			n = m
		}
		limit = n
	}
	after, err = DecodeKeyset(key, q.Get("page_token"), fhash, ncols)
	if err != nil {
		return 0, nil, false, err
	}
	return limit, after, strings.EqualFold(q.Get("include_total"), "true"), nil
}

// KeysetWhere renders the predicate "row sorts strictly after the row with key values after" for the given order;
// add registers a bind argument and returns its placeholder. An empty token yields TRUE.
func KeysetWhere(cols []SortCol, after []*string, add func(any) string) string {
	if after == nil {
		return "TRUE"
	}
	eq := func(i int) string {
		if after[i] == nil {
			return cols[i].Expr + " IS NULL"
		}
		return cols[i].Expr + " = " + add(*after[i]) + "::text::" + cols[i].Type
	}
	var terms []string
	for i, c := range cols {
		var gt string
		switch {
		case after[i] == nil && c.Nullable:
			continue // nothing sorts after NULLS LAST; ties are decided by later columns
		case after[i] == nil:
			gt = "FALSE"
		default:
			op := ">"
			if c.Desc {
				op = "<"
			}
			gt = c.Expr + " " + op + " " + add(*after[i]) + "::text::" + c.Type
			if c.Nullable {
				gt = "(" + gt + " OR " + c.Expr + " IS NULL)"
			}
		}
		conj := make([]string, 0, i+1)
		for j := 0; j < i; j++ {
			conj = append(conj, eq(j))
		}
		conj = append(conj, gt)
		terms = append(terms, "("+strings.Join(conj, " AND ")+")")
	}
	if len(terms) == 0 {
		return "FALSE"
	}
	// Sargable bound on the leading column: the OR expansion alone cannot drive an index range scan, so a deep page
	// would walk the index from its start and filter. "c0 >= v" (or "<=" for DESC) lets Postgres start at v.
	if c := cols[0]; after[0] != nil && !c.Nullable {
		op := ">="
		if c.Desc {
			op = "<="
		}
		return "(" + c.Expr + " " + op + " " + add(*after[0]) + "::text::" + c.Type + " AND (" + strings.Join(terms, " OR ") + "))"
	}
	return "(" + strings.Join(terms, " OR ") + ")"
}

// KeysetNext returns the next_page_token for rows fetched with LIMIT limit+1: keys holds, per fetched row, its
// sort-key values. It returns "" when no further row exists.
func KeysetNext(key []byte, fhash string, limit int, keys [][]*string) string {
	if len(keys) <= limit || limit < 1 {
		return ""
	}
	return EncodeKeyset(key, fhash, keys[limit-1])
}
