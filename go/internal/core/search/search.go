// Package search implements SRCH-01..03: global Ctrl+K search aggregating core + module SearchProviders
// with pg_trgm fuzzy matching, and /me/saved-filters with sharing and ETag concurrency control.
package search

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/hieunyit/webkit/go/internal/core/rbac"
	"github.com/hieunyit/webkit/go/internal/core/search/store"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	logx "github.com/hieunyit/webkit/go/internal/platform/log"
	"github.com/hieunyit/webkit/go/internal/platform/plugingate"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/config"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/etag"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

const MaxSearchResults = 20

func init() {
}

// SearchResult is the spec SearchResult: type is the provider kind, link_path the SPA path. Score only orders results.
type SearchResult struct {
	Kind     string    `json:"type"`
	Module   string    `json:"module"`
	ID       uuid.UUID `json:"id"`
	Title    string    `json:"title"`
	Subtitle string    `json:"subtitle,omitempty"`
	Link     string    `json:"link_path"`
	Score    float64   `json:"-"`
}

type SavedFilter struct {
	ID          uuid.UUID `json:"id"`
	OwnerUserID uuid.UUID `json:"owner_user_id"`
	Name        string    `json:"name"`
	Target      string    `json:"target"`
	Query       string    `json:"query"` // URL query string of the saved list state (spec SavedFilter.query)
	IsShared    bool      `json:"is_shared"`
	IsMine      bool      `json:"is_mine"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Service struct {
	DB            *pgxpool.Pool
	Authz         module.Authz
	Clock         module.Clock
	Enabled       bool
	SearchTimeout time.Duration // defaults to 3s

	mu        sync.RWMutex
	providers []module.SearchProvider
	provMod   map[string]string // provider kind -> module name
	targets   map[string]module.SavedFilterTarget
	targetMod map[string]string // saved filter target code -> module (plugin gate)

	// Plugins leaves the providers and saved-filter targets of plugins that are not enabled out (P1). nil = none.
	Plugins plugingate.Gate
}

// targetActive reports whether a saved-filter target's module is active (plugin gate).
func (s *Service) targetActive(code string) bool {
	s.mu.RLock()
	mod := s.targetMod[code]
	s.mu.RUnlock()
	return mod == "" || plugingate.Active(s.Plugins, mod)
}

func (s *Service) now() time.Time {
	if s.Clock != nil {
		return s.Clock.Now().UTC()
	}
	return time.Now().UTC()
}

// Search aggregates hits across registered SearchProviders, sorted by score, capped at 20 (SRCH-01).
// When scope is non-nil only providers implementing module.ScopedSearchProvider are queried, restricted to that scope and its descendants.
func (s *Service) Search(ctx context.Context, q string, types []string, scope *module.ScopeRef) ([]SearchResult, error) {
	q = strings.TrimSpace(q)
	if utf8.RuneCountInString(q) < 2 {
		return nil, apierr.Validation(apierr.Param("q", apierr.FieldTooShort, "Search query must be at least 2 characters"))
	}
	typeSet := map[string]bool{}
	for _, t := range types {
		t = strings.TrimSpace(t)
		if t != "" {
			typeSet[t] = true
		}
	}

	s.mu.RLock()
	provs := append([]module.SearchProvider(nil), s.providers...)
	provMod := make(map[string]string, len(s.provMod))
	for k, v := range s.provMod {
		provMod[k] = v
	}
	s.mu.RUnlock()

	timeout := s.SearchTimeout
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	sctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	var wg sync.WaitGroup
	var mu sync.Mutex
	var results []SearchResult

	for _, p := range provs {
		if len(typeSet) > 0 && !typeSet[p.Kind()] {
			continue
		}
		if !plugingate.Active(s.Plugins, provMod[p.Kind()]) { // plugin not enabled: no hits from it
			continue
		}
		prov := p
		run := func() ([]module.SearchHit, error) { return prov.Search(sctx, q, MaxSearchResults) }
		if scope != nil {
			sp, ok := prov.(module.ScopedSearchProvider)
			if !ok {
				continue
			}
			run = func() ([]module.SearchHit, error) {
				return sp.SearchIn(sctx, module.SearchQuery{Q: q, Limit: MaxSearchResults, Scope: scope})
			}
		}
		wg.Add(1)
		mod := provMod[prov.Kind()]
		go func() {
			defer wg.Done()
			// A provider (plugin code) that panics must not kill the process: drop its hits, report it (plugin label,
			// webkit_plugin_panics_total{kind="search"}, breaker) and keep the other providers' results (P5).
			defer func() {
				if v := recover(); v != nil {
					if r, ok := s.Plugins.(plugingate.PanicReporter); ok && s.Plugins.IsPlugin(mod) {
						r.RecordPanic(mod, "search", v)
					} else {
						logx.FromContext(ctx).Error("search provider panicked", "module", mod, "kind", prov.Kind(), "panic", fmt.Sprint(v))
					}
				}
			}()
			hits, err := run()
			if err != nil || len(hits) == 0 {
				return
			}
			mu.Lock()
			for _, h := range hits {
				results = append(results, SearchResult{
					Kind:     prov.Kind(),
					Module:   moduleOf(provMod, prov.Kind()),
					ID:       h.ID,
					Title:    h.Title,
					Subtitle: h.Subtitle,
					Link:     h.Link,
					Score:    h.Score,
				})
			}
			mu.Unlock()
		}()
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-sctx.Done():
	}

	mu.Lock()
	collected := append([]SearchResult(nil), results...)
	mu.Unlock()

	sort.SliceStable(collected, func(i, j int) bool {
		if collected[i].Score == collected[j].Score {
			return collected[i].Title < collected[j].Title
		}
		return collected[i].Score > collected[j].Score
	})
	if len(collected) > MaxSearchResults {
		collected = collected[:MaxSearchResults]
	}
	if collected == nil {
		collected = []SearchResult{}
	}
	return collected, nil
}

// searchCandidates is how many rows each KNN branch of SearchUsers hands to the ranking (Q1): 5x the page, at least 50,
// so ties at the cut are mostly kept while the ranked set stays bounded.
func searchCandidates(limit int) int { return max(5*limit, 50) }

// coreUserSearchProvider implements pg_trgm fuzzy search over core.users (SRCH-01, SRCH-03, PRIV-05).
type coreUserSearchProvider struct{ svc *Service }

func (p *coreUserSearchProvider) Kind() string { return "user" }
func (p *coreUserSearchProvider) Label() module.I18n {
	return module.I18n{"vi": "Người dùng", "en": "Users"}
}
func (p *coreUserSearchProvider) Search(ctx context.Context, q string, limit int) ([]module.SearchHit, error) {
	if p.svc.DB == nil {
		return nil, nil
	}
	if p.svc.Authz != nil {
		// EXT2 R2-S7: user:read does not exist (RBAC-02); people search is for those who manage users or assign
		// roles (member:manage anywhere, IAM-10 directory purpose).
		if p.svc.Authz.Check(ctx, "user:manage", nil) != nil && !hasAnywhere(ctx, p.svc.Authz, "member:manage") {
			return nil, nil
		}
	}
	canSeeEmail := p.svc.Authz == nil ||
		p.svc.Authz.Check(ctx, "user:manage", nil) == nil ||
		p.svc.Authz.Check(ctx, "audit:read", nil) == nil

	rows, err := store.New(p.svc.DB).SearchUsers(ctx, store.SearchUsersParams{WithEmail: canSeeEmail, Q: q, Pattern: containsPattern(q), MaxRows: int32(limit), Candidates: int32(searchCandidates(limit))})
	if err != nil {
		return nil, err
	}
	var hits []module.SearchHit
	for _, row := range rows {
		score := row.Score
		if score == 0 {
			score = 0.5
		}
		sub := ""
		if canSeeEmail {
			sub = row.Email
		}
		hits = append(hits, module.SearchHit{
			ID:       row.ID,
			Title:    row.Name,
			Subtitle: sub,
			Link:     "/users/" + row.ID.String(),
			Score:    score,
		})
	}
	return hits, nil
}

// coreGroupSearchProvider searches core.groups (SRCH-01).
type coreGroupSearchProvider struct{ svc *Service }

func (p *coreGroupSearchProvider) Kind() string { return "group" }
func (p *coreGroupSearchProvider) Label() module.I18n {
	return module.I18n{"vi": "Nhóm", "en": "Groups"}
}
func (p *coreGroupSearchProvider) Search(ctx context.Context, q string, limit int) ([]module.SearchHit, error) {
	if p.svc.DB == nil {
		return nil, nil
	}
	if p.svc.Authz != nil {
		// EXT2 R2-S7: group:read does not exist (RBAC-02); groups are visible to group:manage and to role assigners.
		if p.svc.Authz.Check(ctx, "group:manage", nil) != nil && !hasAnywhere(ctx, p.svc.Authz, "member:manage") {
			return nil, nil
		}
	}
	rows, err := store.New(p.svc.DB).SearchGroups(ctx, store.SearchGroupsParams{Q: q, Pattern: containsPattern(q), MaxRows: int32(limit)})
	if err != nil {
		return nil, nil
	}
	var hits []module.SearchHit
	for _, row := range rows {
		score := row.Score
		if score == 0 {
			score = 0.5
		}
		hits = append(hits, module.SearchHit{
			ID:    row.ID,
			Title: row.Name,
			Link:  "/groups/" + row.ID.String(),
			Score: score,
		})
	}
	return hits, nil
}

// Module is the core search & saved filters component.
type Module struct {
	module.Base
	svc *Service
}

func New() *Module {
	return &Module{svc: &Service{
		Enabled: true,
		targets: map[string]module.SavedFilterTarget{},
	}}
}

func Component() module.Module { return New() }

func (m *Module) Name() string      { return "search" }
func (m *Module) IsCore()           {}
func (m *Module) Service() *Service { return m.svc }

func (m *Module) Extensions() module.Extensions {
	return module.Extensions{
		Search: []module.SearchProvider{
			&coreUserSearchProvider{svc: m.svc},
			&coreGroupSearchProvider{svc: m.svc},
		},
		SavedFilters: []module.SavedFilterTarget{
			{Code: "users", Label: module.I18n{"vi": "Người dùng", "en": "Users"}, Permission: "user:manage"},
			{Code: "groups", Label: module.I18n{"vi": "Nhóm", "en": "Groups"}, Permission: "group:manage"},
			{Code: "jobs", Label: module.I18n{"vi": "Hàng đợi job", "en": "Jobs"}, Permission: "system:manage"},
		},
	}
}

// SetPluginGate implements plugingate.Aware.
func (m *Module) SetPluginGate(g plugingate.Gate) { m.svc.Plugins = g }

func (m *Module) SetRegistry(r module.Registry) error {
	m.svc.mu.Lock()
	defer m.svc.mu.Unlock()
	m.svc.providers = nil
	m.svc.provMod = map[string]string{}
	m.svc.targets = map[string]module.SavedFilterTarget{}
	m.svc.targetMod = map[string]string{}
	for _, ext := range r.Extensions {
		m.svc.providers = append(m.svc.providers, ext.Search...)
		for _, sp := range ext.Search {
			m.svc.provMod[sp.Kind()] = ext.Module
		}
		for _, t := range ext.SavedFilters {
			m.svc.targets[t.Code] = t
			m.svc.targetMod[t.Code] = ext.Module
		}
	}
	return nil
}

func (m *Module) Init(_ context.Context, d module.Deps) error {
	m.svc.DB = d.DB
	m.svc.Authz = d.Authz
	m.svc.Clock = d.Clock
	if root := config.RootOf(d.Config); root != nil {
		m.svc.Enabled = root.Feature("saved_filters") // features.saved_filters (SRCH-02)
	} else if d.Config != nil {
		m.svc.Enabled = d.Config.Bool("saved_filters", true)
	}
	return nil
}

func (m *Module) Routes(r module.Router) {
	p := module.Authenticated()
	r.GET("/search", m.handleSearch, p)
	on := func() bool { return m.svc.Enabled } // features.saved_filters=false turns the saved-filter routes off (SRCH-02)
	r.GET("/me/saved-filters", httpx.Gate(on, m.handleListFilters), p)
	r.POST("/me/saved-filters", httpx.Gate(on, m.handleCreateFilter), p)
	r.PATCH("/me/saved-filters/{saved_filter_id}", httpx.Gate(on, m.handlePatchFilter), p, module.MergePatch())
	r.DELETE("/me/saved-filters/{saved_filter_id}", httpx.Gate(on, m.handleDeleteFilter), p)
}

func (m *Module) handleSearch(w http.ResponseWriter, r *http.Request) {
	if _, err := httpx.RequireActor(r); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	q := r.URL.Query().Get("q")
	var types []string
	if ts := r.URL.Query().Get("types"); ts != "" {
		types = strings.Split(ts, ",")
	}
	scope, _, err := rbac.ParseScopeQuery(r.URL.Query().Get("scope")) // "global" = no scope restriction
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items, err := m.svc.Search(r.Context(), q, types, scope)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "search", items, "search", q, strings.Join(types, ","), r.URL.Query().Get("scope"))
}

// toSavedFilter converts a generated row; an unreadable query column yields an empty query.
func toSavedFilter(row store.CoreSavedFilter) SavedFilter {
	sf := SavedFilter{
		ID: row.ID, OwnerUserID: row.OwnerUserID, Name: row.Name, Target: row.Target, IsShared: row.IsShared,
		Version: row.Version, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
	if json.Unmarshal(row.Query, &sf.Query) != nil { // rows saved before query became a string hold a JSON object: keep it as text
		sf.Query = string(row.Query)
	}
	return sf
}

func (m *Module) handleListFilters(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	target := r.URL.Query().Get("target")
	rows, err := store.New(db.CustomPlans(m.svc.DB)).ListSavedFilters(r.Context(), store.ListSavedFiltersParams{Me: a.ID, Target: target})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	items := make([]SavedFilter, 0, len(rows))
	for _, row := range rows {
		sf := toSavedFilter(row)
		if !m.svc.targetActive(sf.Target) { // filters of a disabled plugin are kept but not listed
			continue
		}
		sf.IsMine = sf.OwnerUserID == a.ID
		items = append(items, sf)
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "search", items, "saved-filters", target)
}

func (m *Module) handleCreateFilter(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var body struct {
		Name     string `json:"name"`
		Target   string `json:"target"`
		Query    string `json:"query"`
		IsShared bool   `json:"is_shared"`
	}
	if err := httpx.Decode(r, &body); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	var ferrs []apierr.FieldError
	body.Name = strings.TrimSpace(body.Name)
	body.Target = strings.TrimSpace(body.Target)
	if body.Name == "" {
		ferrs = append(ferrs, apierr.Field("/name", "required", "name is required"))
	}
	if body.Target == "" {
		ferrs = append(ferrs, apierr.Field("/target", "required", "target is required"))
	} else {
		m.svc.mu.RLock()
		_, known := m.svc.targets[body.Target]
		hasTargets := len(m.svc.targets) > 0
		m.svc.mu.RUnlock()
		if hasTargets && !known {
			ferrs = append(ferrs, apierr.Field("/target", "not_found_reference", "Unknown target"))
		} else if known && !m.svc.targetActive(body.Target) {
			httpx.Fail(w, r, apierr.New(apierr.CodePluginDisabled).With("target", body.Target))
			return
		}
	}
	if len(ferrs) > 0 {
		httpx.Fail(w, r, apierr.Validation(ferrs...))
		return
	}
	qb, _ := json.Marshal(body.Query)
	id, err := uuid.NewV7()
	if err != nil {
		id = uuid.New()
	}
	now := m.svc.now()
	dbq := store.New(m.svc.DB)
	row, err := dbq.InsertSavedFilter(r.Context(), store.InsertSavedFilterParams{
		ID: id, OwnerUserID: a.ID, Name: body.Name, Target: body.Target, Query: qb, IsShared: body.IsShared, Now: now,
	})
	sf := toSavedFilter(row)
	if err != nil {
		if db.IsUniqueViolation(err) {
			conflictID, _ := dbq.GetSavedFilterIDByName(r.Context(), store.GetSavedFilterIDByNameParams{OwnerUserID: a.ID, Target: body.Target, Name: body.Name})
			httpx.Fail(w, r, apierr.AlreadyExists(conflictID.String()))
			return
		}
		httpx.Fail(w, r, err)
		return
	}
	sf.Query = body.Query
	sf.IsMine = true
	etag.Set(w, sf.Version)
	w.Header().Set("Cache-Control", "no-store")
	httpx.Created(w, "/api/v1/me/saved-filters/"+sf.ID.String(), sf)
}

func (m *Module) handlePatchFilter(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "saved_filter_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	ct := r.Header.Get("Content-Type")
	if !strings.HasPrefix(ct, "application/json") && !strings.HasPrefix(ct, "application/merge-patch+json") {
		httpx.Fail(w, r, apierr.New("unsupported_media_type"))
		return
	}
	var patch struct {
		Name     *string `json:"name"`
		Query    *string `json:"query"`
		IsShared *bool   `json:"is_shared"`
	}
	if err := httpx.DecodeMergePatch(r, &patch); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	dbq := store.New(m.svc.DB)
	cur, err := dbq.GetSavedFilter(r.Context(), id)
	sf := toSavedFilter(cur)
	if err != nil {
		httpx.Fail(w, r, db.NotFound(err))
		return
	}
	if sf.OwnerUserID != a.ID {
		httpx.Fail(w, r, apierr.PermissionDenied(""))
		return
	}
	if err := etag.CheckIfMatch(r, sf.Version); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if patch.Name != nil {
		sf.Name = strings.TrimSpace(*patch.Name)
		if sf.Name == "" {
			httpx.Fail(w, r, apierr.Validation(apierr.Field("/name", "required", "name cannot be empty")))
			return
		}
	}
	if patch.Query != nil {
		sf.Query = *patch.Query
	}
	if patch.IsShared != nil {
		sf.IsShared = *patch.IsShared
	}
	newQB, _ := json.Marshal(sf.Query)
	now := m.svc.now()
	upd, err := dbq.UpdateSavedFilter(r.Context(), store.UpdateSavedFilterParams{
		ID: id, Name: sf.Name, Query: newQB, IsShared: sf.IsShared, Now: now, Version: sf.Version,
	})
	sf.Version, sf.UpdatedAt = upd.Version, upd.UpdatedAt
	if db.IsNoRows(err) {
		httpx.Fail(w, r, apierr.New("etag_mismatch"))
		return
	}
	if err != nil {
		if db.IsUniqueViolation(err) {
			httpx.Fail(w, r, apierr.AlreadyExists(""))
			return
		}
		httpx.Fail(w, r, err)
		return
	}
	sf.IsMine = true
	etag.Set(w, sf.Version)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, sf)
}

func (m *Module) handleDeleteFilter(w http.ResponseWriter, r *http.Request) {
	a, err := httpx.RequireActor(r)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	id, err := uuid.Parse(chi.URLParam(r, "saved_filter_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	dbq := store.New(m.svc.DB)
	cur, err := dbq.GetSavedFilter(r.Context(), id)
	owner, ver := cur.OwnerUserID, cur.Version
	if err != nil {
		httpx.Fail(w, r, db.NotFound(err))
		return
	}
	if owner != a.ID {
		httpx.Fail(w, r, apierr.PermissionDenied(""))
		return
	}
	if err := etag.CheckIfMatch(r, ver); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	n, err := dbq.DeleteSavedFilter(r.Context(), store.DeleteSavedFilterParams{ID: id, Version: ver})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if n == 0 {
		httpx.Fail(w, r, apierr.ETagMismatch())
		return
	}
	httpx.NoContent(w)
}

// moduleOf names the module owning a provider kind; the core user provider (registered by search itself) is "core".
func moduleOf(m map[string]string, kind string) string {
	if v := m[kind]; v != "" {
		return v
	}
	return "core"
}

// containsPattern builds an ILIKE "contains" pattern with %, _ and \ escaped (EXT M9 / EXT2 R2-S7), so user input
// is matched literally.
func containsPattern(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`).Replace(s) + "%"
}

// hasAnywhere reports perm held system-wide or, when the Authz supports it, at any scope.
func hasAnywhere(ctx context.Context, az module.Authz, perm string) bool {
	if az.Check(ctx, perm, nil) == nil {
		return true
	}
	if a, ok := az.(interface {
		HasAnyScopePermission(context.Context, string) (bool, error)
	}); ok {
		yes, err := a.HasAnyScopePermission(ctx, perm)
		return err == nil && yes
	}
	return false
}
