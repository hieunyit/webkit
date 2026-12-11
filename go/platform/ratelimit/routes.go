package ratelimit

import (
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/hieunyit/webkit/go/module"
)

// RouteRules applies the per-route rules of spec section 7 (search, imports/exports, client-errors, SSO authorize and
// callback) by method and path (path relative to /api/v1). SCIM (per token) and back-channel logout are enforced in
// the sso module because they key on the SCIM token and need the IdP CIDR check first.
func RouteRules(limiter Limiter, ipFn func(*http.Request) string) func(http.Handler) http.Handler {
	search := Middleware(limiter, SearchRule(ipFn))
	dataio := Middleware(limiter, ImportExportRule(ipFn))
	clientErrors := Middleware(limiter, ClientErrorsRule(ipFn))
	ssoAuth := Middleware(limiter, SSOAuthRule(ipFn))
	return func(next http.Handler) http.Handler {
		s, d, c, a := search(next), dataio(next), clientErrors(next), ssoAuth(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			p := strings.TrimPrefix(r.URL.Path, "/api/v1")
			switch {
			case r.Method == http.MethodGet && p == "/search":
				s.ServeHTTP(w, r)
			case r.Method == http.MethodPost && (p == "/imports" || p == "/exports"):
				d.ServeHTTP(w, r)
			case r.Method == http.MethodPost && p == "/client-errors":
				c.ServeHTTP(w, r)
			case r.Method == http.MethodGet && strings.HasPrefix(p, "/auth/sso/") && (strings.HasSuffix(p, "/authorize") || strings.HasSuffix(p, "/callback")):
				a.ServeHTTP(w, r)
			default:
				next.ServeHTTP(w, r)
			}
		})
	}
}

// BulkReadLimit is the hourly per-actor list-read volume that raises a security alert (spec section 7).
const BulkReadLimit = 20000

// BulkReadAlert counts the page_size requested by each actor's list reads (GET on collection endpoints) over a
// rolling hour and calls alert once per actor per hour when the total exceeds limit.
func BulkReadAlert(limit int, now func() time.Time, alert func(r *http.Request, actor string, total int)) func(http.Handler) http.Handler {
	if now == nil {
		now = time.Now
	}
	type bucket struct {
		start   time.Time
		total   int
		alerted bool
	}
	var mu sync.Mutex
	buckets := map[string]*bucket{}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				if act, ok := module.ActorFrom(r.Context()); ok && r.URL.Query().Has("page_size") || ok && isList(r.URL.Path) {
					n := 50
					if v, err := strconv.Atoi(r.URL.Query().Get("page_size")); err == nil && v > 0 {
						n = v
					}
					key := act.SubjectType + ":" + act.ID.String()
					t := now()
					mu.Lock()
					b := buckets[key]
					if b == nil || t.Sub(b.start) >= time.Hour {
						if len(buckets) > 10000 {
							buckets = map[string]*bucket{}
						}
						b = &bucket{start: t}
						buckets[key] = b
					}
					b.total += n
					fire := b.total > limit && !b.alerted
					if fire {
						b.alerted = true
					}
					total := b.total
					mu.Unlock()
					if fire && alert != nil {
						alert(r, key, total)
					}
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// isList reports whether the path looks like a collection (no trailing id segment is checked cheaply: even
// segment count after /api/v1 means a collection such as /users or /users/{id}/groups).
func isList(path string) bool {
	segs := strings.Split(strings.Trim(strings.TrimPrefix(path, "/api/v1"), "/"), "/")
	return len(segs)%2 == 1
}
