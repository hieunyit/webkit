// Package csvlist adds `Accept: text/csv` content negotiation to JSON list endpoints (spec 4 header table, CSV-02):
// the request is served by the endpoint's own JSON handler (so filters, authorization, scope limits and field masking are
// exactly those of the JSON list), page by page, and the items are written as CSV. It is generic: a module opts a list route in
// by path, no per-module export code is needed.
package csvlist

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sort"
	"strconv"
	"strings"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/module"
)

// MaxRows is the synchronous export limit of spec 3.x (CSV-02): up to 5,000 rows; above it use POST /exports.
const MaxRows = 5000

// Route opts one list path (relative to /api/v1, e.g. "/users") in. Permission, when set, is an extra permission
// (the export permission) required on top of the list's own read permission.
type Route struct {
	Path       string
	Permission string
	Filename   string // download name without extension; defaults to the last path segment
}

type Options struct {
	Routes  []Route
	Authz   module.Authz
	MaxRows int
	// Audit is called after a successful export (spec: sync exports are audited like background ones).
	Audit func(ctx context.Context, path string, rows int)
}

// sensitive keys never leave in a CSV even if a list endpoint returned them.
var sensitive = []string{"password", "secret", "token_hash", "recovery", "otp_seed", "private_key"}

// Middleware returns the negotiation middleware; place it after authentication (the Actor must be in the context).
func Middleware(o Options) func(http.Handler) http.Handler {
	if o.MaxRows <= 0 {
		o.MaxRows = MaxRows
	}
	routes := map[string]Route{}
	for _, r := range o.Routes {
		routes[r.Path] = r
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || !wantsCSV(r.Header.Get("Accept")) {
				next.ServeHTTP(w, r)
				return
			}
			route, ok := routes[strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1"), "/")]
			if !ok {
				next.ServeHTTP(w, r)
				return
			}
			serve(w, r, next, route, o)
		})
	}
}

// wantsCSV: text/csv is the preferred type (listed, with no better-weighted JSON alternative).
func wantsCSV(accept string) bool {
	best, bestQ := "", -1.0
	for _, part := range strings.Split(accept, ",") {
		mt, params, _ := strings.Cut(strings.TrimSpace(part), ";")
		q := 1.0
		if _, qs, ok := strings.Cut(params, "q="); ok {
			if v, err := strconv.ParseFloat(strings.TrimSpace(qs), 64); err == nil {
				q = v
			}
		}
		mt = strings.ToLower(strings.TrimSpace(mt))
		if mt == "text/csv" && q > bestQ {
			best, bestQ = mt, q
		}
		if (mt == "application/json" || mt == "*/*") && q > bestQ {
			best, bestQ = mt, q
		}
	}
	return best == "text/csv"
}

func serve(w http.ResponseWriter, r *http.Request, next http.Handler, route Route, o Options) {
	if route.Permission != "" && o.Authz != nil {
		if err := o.Authz.Check(r.Context(), route.Permission, nil); err != nil {
			apierr.Write(w, r, apierr.PermissionDenied(route.Permission))
			return
		}
	}
	q := r.URL.Query()
	q.Set("page_size", "200")
	q.Del("fields")
	var cols []string
	seen := map[string]bool{}
	var rows []map[string]string
	token := ""
	for {
		if token != "" {
			q.Set("page_token", token)
		}
		inner := r.Clone(r.Context())
		inner.URL = &url.URL{Path: r.URL.Path, RawQuery: q.Encode()}
		inner.RequestURI = inner.URL.RequestURI()
		inner.Header = r.Header.Clone()
		inner.Header.Set("Accept", "application/json")
		rec := httptest.NewRecorder()
		next.ServeHTTP(rec, inner)
		if rec.Code != http.StatusOK {
			for k, v := range rec.Header() { // pass the endpoint's own error through unchanged
				w.Header()[k] = v
			}
			w.WriteHeader(rec.Code)
			_, _ = w.Write(rec.Body.Bytes())
			return
		}
		var page struct {
			Items []json.RawMessage `json:"items"`
			Next  string            `json:"next_page_token"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			apierr.Write(w, r, apierr.Internal(err))
			return
		}
		for _, raw := range page.Items {
			keys, vals, err := flatten(raw)
			if err != nil {
				apierr.Write(w, r, apierr.Internal(err))
				return
			}
			for _, k := range keys {
				if !seen[k] {
					seen[k] = true
					cols = append(cols, k)
				}
			}
			rows = append(rows, vals)
		}
		if len(rows) > o.MaxRows {
			apierr.Write(w, r, apierr.PayloadTooLarge().WithDetail("Direct export is limited to "+strconv.Itoa(o.MaxRows)+" rows; narrow the filter or use POST /exports").With("max_rows", o.MaxRows))
			return
		}
		if page.Next == "" {
			break
		}
		token = page.Next
	}
	sort.SliceStable(cols, func(i, j int) bool { return cols[i] == "id" && cols[j] != "id" })
	var buf bytes.Buffer
	cw := csv.NewWriter(&buf)
	_ = cw.Write(cols)
	for _, row := range rows {
		rec := make([]string, len(cols))
		for i, c := range cols {
			rec[i] = escapeCell(row[c])
		}
		_ = cw.Write(rec)
	}
	cw.Flush()
	name := route.Filename
	if name == "" {
		name = route.Path[strings.LastIndex(route.Path, "/")+1:]
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, &buf)
	if o.Audit != nil {
		o.Audit(r.Context(), route.Path, len(rows))
	}
}

// flatten returns the top-level keys in document order and their CSV cell text: strings as is, numbers and booleans
// literally, null empty, nested objects/arrays as compact JSON. Sensitive keys are dropped.
func flatten(raw json.RawMessage) ([]string, map[string]string, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if _, err := dec.Token(); err != nil { // '{'
		return nil, nil, err
	}
	var keys []string
	vals := map[string]string{}
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return nil, nil, err
		}
		k := kt.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, nil, err
		}
		if isSensitive(k) {
			continue
		}
		keys = append(keys, k)
		var s string
		switch {
		case len(v) > 0 && v[0] == '"':
			_ = json.Unmarshal(v, &s) // decode-ignored: v is a string token the decoder already accepted
		case string(v) == "null":
		default:
			s = string(v)
		}
		vals[k] = s
	}
	return keys, vals, nil
}

func isSensitive(k string) bool {
	lk := strings.ToLower(k)
	for _, s := range sensitive {
		if strings.Contains(lk, s) {
			return true
		}
	}
	return false
}

// escapeCell neutralises spreadsheet formula injection (CSV-03): a leading = + - @ tab or CR gets a quote prefix,
// except plain numbers. Same rule as dataio.EscapeCell.
func escapeCell(s string) string {
	if s == "" || !strings.ContainsRune("=+-@\t\r\n", rune(s[0])) {
		return s
	}
	if _, err := strconv.ParseFloat(s, 64); err == nil && !strings.ContainsAny(s, "nNiIxXpP_") {
		return s
	}
	return "'" + s
}
