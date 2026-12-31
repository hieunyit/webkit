package rbac

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

// GET /scope-kinds and GET /scopes:search back the scope picker of the role assignment and API token forms: the user chooses
// the object by name instead of typing <module>.<type>:<id>. /scope-kinds returns labels only. /scopes returns the
// objects where the caller holds member:manage (role assignment; 403 if held nowhere, as POST /role-bindings) or, with
// permission=, at least one of the given permissions (token scope).

// ScopeKindView is the ScopeKind schema.
type ScopeKindView struct {
	Module string      `json:"module"`
	Type   string      `json:"type"`
	Label  module.I18n `json:"label"`
}

const (
	scopeSearchDefault = 20
	scopeSearchMax     = 50
	// scopeSearchScan bounds the objects read from the provider when the caller holds member:manage in some scopes
	// only: each candidate is checked, and those outside are dropped.
	scopeSearchScan  = 200
	scopeSearchPerms = 50
)

func (s *Service) handleListScopeKinds(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	items := make([]ScopeKindView, 0, len(s.scopesByFull))
	for _, e := range s.scopesByFull {
		label := e.Provider.Label()
		if label == nil {
			label = module.I18n{}
		}
		items = append(items, ScopeKindView{Module: e.Module, Type: e.Provider.Kind(), Label: module.I18n{
			"vi": cmp.Or(label["vi"], label["en"], e.Provider.Kind()), "en": cmp.Or(label["en"], label["vi"], e.Provider.Kind())}})
	}
	s.mu.RUnlock()
	slices.SortFunc(items, func(a, b ScopeKindView) int {
		return cmp.Or(cmp.Compare(a.Module, b.Module), cmp.Compare(a.Type, b.Type))
	})
	pagination.WriteSlice(w, r, "rbac", items)
}

func (s *Service) handleSearchScopes(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	qs := r.URL.Query()
	mod, kind, ok := strings.Cut(qs.Get("kind"), ".")
	if !ok || mod == "" || kind == "" {
		httpx.Fail(w, r, apierr.Validation(apierr.FieldError{Parameter: "kind", Code: "invalid_format", Message: "kind must be <module>.<type>, as listed by GET /scope-kinds"}))
		return
	}
	limit := scopeSearchDefault
	if v := qs.Get("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > scopeSearchMax {
			httpx.Fail(w, r, apierr.Validation(apierr.FieldError{Parameter: "limit", Code: "out_of_range", Message: "limit must be 1 to 50"}))
			return
		}
		limit = n
	}
	// OpenAPI validates the raw parameter. The handler bounds the trimmed value passed to the provider.
	q := strings.TrimSpace(qs.Get("q"))
	if utf8.RuneCountInString(q) > 200 {
		httpx.Fail(w, r, apierr.Validation(apierr.FieldError{Parameter: "q", Code: "too_long", Message: "q is at most 200 characters"}))
		return
	}
	perms := slices.Compact(slices.Sorted(slices.Values(qs["permission"])))
	if len(perms) > scopeSearchPerms || slices.ContainsFunc(perms, func(p string) bool { return p == "" || len(p) > 200 }) {
		httpx.Fail(w, r, apierr.Validation(apierr.FieldError{Parameter: "permission", Code: "invalid_format", Message: "permission is 1 to 50 non-empty codes"}))
		return
	}
	if len(perms) == 0 {
		ok, err := s.HasAnyScopePermission(ctx, "member:manage")
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if !ok {
			httpx.Fail(w, r, &module.PermissionError{Permission: "member:manage"})
			return
		}
		perms = []string{"member:manage"}
	}
	s.mu.RLock()
	entry, found := s.scopesByFull[mod+"."+kind]
	s.mu.RUnlock()
	if !found {
		httpx.Fail(w, r, apierr.NotFound())
		return
	}
	all := false
	for _, p := range perms {
		set, err := s.ScopeFilter(ctx, p, mod+"."+kind)
		if err != nil {
			httpx.Fail(w, r, err)
			return
		}
		if set.All {
			all = true
			break
		}
	}
	scan := limit
	if !all {
		scan = scopeSearchScan
	}
	infos, err := entry.Provider.List(ctx, q, scan)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items := make([]ScopeRefView, 0, min(limit, len(infos)))
	for _, info := range infos {
		if len(items) == limit {
			break
		}
		if !all {
			// Check, not set.IDs: a permission held at a parent scope also covers its children.
			held, err := s.holdsAny(ctx, perms, &module.ScopeRef{Module: mod, Kind: kind, ID: info.ID})
			if err != nil {
				httpx.Fail(w, r, err)
				return
			}
			if !held {
				continue
			}
		}
		items = append(items, ScopeRefView{Module: mod, Type: kind, ID: info.ID, Name: info.Name, Path: info.Path})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}

// holdsAny reports whether the caller holds one of perms on scope (with its ancestors).
func (s *Service) holdsAny(ctx context.Context, perms []string, scope *module.ScopeRef) (bool, error) {
	for _, p := range perms {
		err := s.Check(ctx, p, scope)
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, module.ErrPermissionDenied) {
			return false, err
		}
	}
	return false, nil
}
