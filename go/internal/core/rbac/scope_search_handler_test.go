package rbac

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/hieunyit/webkit/api"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/reqvalidate"
	"github.com/hieunyit/webkit/go/module"
)

type scopeSearchQueryRecorder struct {
	module.ScopeProvider
	queries []string
}

func (*scopeSearchQueryRecorder) Kind() string { return "customer" }

func (p *scopeSearchQueryRecorder) List(_ context.Context, q string, _ int) ([]module.ScopeInfo, error) {
	p.queries = append(p.queries, q)
	return nil, nil
}

func TestScopeSearchQueryLength(t *testing.T) {
	const (
		path = "/api/v1/scopes:search"
		kind = "inventory.customer"
		perm = "member:manage"
	)
	validator, err := reqvalidate.New(api.CoreSpec, reqvalidate.Enforce, nil)
	if err != nil {
		t.Fatal(err)
	}
	provider := &scopeSearchQueryRecorder{}
	s := NewService(nil, nil, nil)
	s.RegisterScope("inventory", provider)
	actor := module.Actor{SubjectType: "user", ID: uuid.New()}

	var reachedHandler bool
	direct := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reachedHandler = true
		s.handleSearchScopes(w, r)
	})
	validated := validator.Wrap(http.MethodGet, path, reqvalidate.RouteOptions{}, direct)

	for _, tc := range []struct {
		name              string
		q                 string
		want              string
		tooLongAfterTrim  bool
		tooLongBeforeTrim bool
	}{
		{name: "ascii_199", q: strings.Repeat("x", 199), want: strings.Repeat("x", 199)},
		{name: "ascii_200", q: strings.Repeat("x", 200), want: strings.Repeat("x", 200)},
		{name: "ascii_201", q: strings.Repeat("x", 201), tooLongAfterTrim: true, tooLongBeforeTrim: true},
		{name: "vietnamese_199", q: strings.Repeat("ế", 199), want: strings.Repeat("ế", 199)},
		{name: "vietnamese_200", q: strings.Repeat("ế", 200), want: strings.Repeat("ế", 200)},
		{name: "vietnamese_201", q: strings.Repeat("ế", 201), tooLongAfterTrim: true, tooLongBeforeTrim: true},
		{name: "combining_199", q: strings.Repeat("a\u0301", 99) + "a", want: strings.Repeat("a\u0301", 99) + "a"},
		{name: "combining_200", q: strings.Repeat("a\u0301", 100), want: strings.Repeat("a\u0301", 100)},
		{name: "combining_201", q: strings.Repeat("a\u0301", 100) + "a", tooLongAfterTrim: true, tooLongBeforeTrim: true},
		{name: "trimmed_within_raw_limit", q: "\u2003" + strings.Repeat("ế", 198) + "\t", want: strings.Repeat("ế", 198)},
		{name: "only_raw_exceeds_limit", q: " " + strings.Repeat("ế", 200) + "\t", want: strings.Repeat("ế", 200), tooLongBeforeTrim: true},
		{name: "both_exceed_limit", q: " " + strings.Repeat("ế", 201) + "\t", tooLongAfterTrim: true, tooLongBeforeTrim: true},
		{name: "whitespace_only", q: "\u2003 \t", want: ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, layer := range []struct {
				name       string
				handler    http.Handler
				tooLong    bool
				wantInvoke bool
			}{
				{"handler", direct, tc.tooLongAfterTrim, true},
				{"validator", validated, tc.tooLongBeforeTrim, !tc.tooLongBeforeTrim},
			} {
				t.Run(layer.name, func(t *testing.T) {
					provider.queries = nil
					reachedHandler = false
					qs := url.Values{"kind": {kind}, "q": {tc.q}}
					req := httptest.NewRequest(http.MethodGet, path+"?"+qs.Encode(), nil)
					ctx := module.WithRequestMemo(module.WithActor(req.Context(), actor))
					// Give the actor a global grant using the request memo so the query checks can run without PostgreSQL.
					memo := module.RequestMemoFrom(ctx)
					memo.Set(anyKey{who: memoWho(ctx), perm: perm}, true)
					memo.Set(scopeKey{who: memoWho(ctx), perm: perm, kind: kind}, module.ScopeSet{All: true})
					rec := httptest.NewRecorder()
					layer.handler.ServeHTTP(rec, req.WithContext(ctx))
					if reachedHandler != layer.wantInvoke {
						t.Errorf("reached handler = %v, want %v", reachedHandler, layer.wantInvoke)
					}
					if !layer.tooLong {
						if rec.Code != http.StatusOK || len(provider.queries) != 1 || provider.queries[0] != tc.want {
							t.Fatalf("status %d, provider queries %q, want one query %q: %s", rec.Code, provider.queries, tc.want, rec.Body)
						}
						return
					}
					var problem struct {
						Code   string              `json:"code"`
						Errors []apierr.FieldError `json:"errors"`
					}
					if rec.Code != http.StatusUnprocessableEntity || json.Unmarshal(rec.Body.Bytes(), &problem) != nil ||
						problem.Code != "validation_failed" || len(problem.Errors) != 1 ||
						problem.Errors[0].Parameter != "q" || problem.Errors[0].Code != apierr.FieldTooLong || len(provider.queries) != 0 {
						t.Fatalf("status %d, provider queries %q, want 422 with q/too_long: %s", rec.Code, provider.queries, rec.Body)
					}
				})
			}
		})
	}
}
