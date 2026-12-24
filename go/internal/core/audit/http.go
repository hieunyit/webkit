package audit

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/hieunyit/webkit/go/internal/core/audit/store"
	"github.com/hieunyit/webkit/go/internal/platform/besteffort"
	apierr "github.com/hieunyit/webkit/go/internal/platform/errors"
	"github.com/hieunyit/webkit/go/internal/platform/httpx"
	"github.com/hieunyit/webkit/go/module"
	"github.com/hieunyit/webkit/go/platform/db"
	"github.com/hieunyit/webkit/go/platform/pagination"
)

type Filter struct {
	OccurredAfter  time.Time
	OccurredBefore time.Time // inclusive upper bound (legacy)
	// OccurredUntil is the end-exclusive upper bound (occurred_until); exclusive with OccurredBefore.
	OccurredUntil time.Time
	ActorID       *uuid.UUID
	Action        string
	Module        string
	TargetType    string
	TargetID      *uuid.UUID
	Scope         *module.ScopeRef
	Result        string
	BatchID       *uuid.UUID
	RequestID     string
	PageSize      int
	PageToken     string
	IncludeTotal  bool
	// IncludeHiddenCount (include_hidden_count=true) adds hidden_count: events matching the filter in scopes the
	// caller cannot read (0 for a global audit:read holder).
	IncludeHiddenCount bool
}

type ListResult struct {
	Items         []Event `json:"items"`
	NextPageToken string  `json:"next_page_token,omitempty"`
	TotalSize     *int64  `json:"total_size,omitempty"`
	HiddenCount   *int64  `json:"hidden_count,omitempty"`
}

type cursorPayload struct {
	T int64  `json:"t"`           // occurred_at unix micro
	I string `json:"i"`           // id uuid
	F string `json:"f"`           // filter hash
	A int64  `json:"a,omitempty"` // filter occurred_after unix nanoseconds
	B int64  `json:"b,omitempty"` // filter occurred_before unix nanoseconds
}

func filterHash(f Filter) string {
	h := sha256.New()
	parts := []string{
		f.OccurredAfter.UTC().Format(time.RFC3339Nano),
		f.OccurredBefore.UTC().Format(time.RFC3339Nano),
		f.Action, f.Module, f.TargetType, f.Result, f.RequestID,
	}
	if f.ActorID != nil {
		parts = append(parts, "a:"+f.ActorID.String())
	}
	if f.TargetID != nil {
		parts = append(parts, "t:"+f.TargetID.String())
	}
	if f.BatchID != nil {
		parts = append(parts, "b:"+f.BatchID.String())
	}
	if f.Scope != nil {
		parts = append(parts, "s:"+f.Scope.Module+"."+f.Scope.Kind+":"+f.Scope.ID.String())
	}
	h.Write([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h.Sum(nil)[:8])
}

func (s *Service) signCursor(p cursorPayload) string {
	b, _ := json.Marshal(p) //nolint:errcheck // the cursor payload (strings, ids, a database timestamp) always marshals
	mac := hmac.New(sha256.New, pagination.KeyFor("audit"))
	mac.Write(b)
	sig := mac.Sum(nil)[:16]
	combined := append(sig, b...)
	return base64.RawURLEncoding.EncodeToString(combined)
}

func (s *Service) verifyCursor(tok, wantFilterHash string) (*cursorPayload, error) {
	p, err := s.decodeCursor(tok)
	if err != nil {
		return nil, err
	}
	if p.F != wantFilterHash {
		return nil, apierr.InvalidRequest("page_token does not match the filter")
	}
	return p, nil
}

func (s *Service) decodeCursor(tok string) (*cursorPayload, error) {
	raw, err := base64.RawURLEncoding.DecodeString(tok)
	if err != nil || len(raw) <= 16 {
		return nil, apierr.InvalidRequest("Invalid page_token")
	}
	sig, body := raw[:16], raw[16:]
	mac := hmac.New(sha256.New, pagination.KeyFor("audit"))
	mac.Write(body)
	if !hmac.Equal(sig, mac.Sum(nil)[:16]) {
		return nil, apierr.InvalidRequest("Invalid page_token")
	}
	var p cursorPayload
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, apierr.InvalidRequest("Invalid page_token")
	}
	return &p, nil
}

type scopeAccess struct {
	Global    bool
	AllowedID map[scopeKeyRef][]uuid.UUID // {module, kind} -> ids
}

func (s *Service) resolveAuditAccess(ctx context.Context, requestedScope *module.ScopeRef) (*scopeAccess, error) {
	if _, ok := module.ActorFrom(ctx); !ok {
		return nil, apierr.Unauthenticated()
	}
	if s.Authz == nil {
		return nil, apierr.Internal(errors.New("authz not configured"))
	}
	if requestedScope != nil {
		if err := s.Authz.Check(ctx, "audit:read", requestedScope); err != nil {
			return nil, mapAuthzErr(err, "audit:read")
		}
		return &scopeAccess{
			Global:    false,
			AllowedID: map[scopeKeyRef][]uuid.UUID{{Module: requestedScope.Module, Kind: requestedScope.Kind}: {requestedScope.ID}},
		}, nil
	}
	if err := s.Authz.Check(ctx, "audit:read", nil); err == nil {
		return &scopeAccess{Global: true}, nil
	}
	// Check scoped audit:read across registered ScopeProviders (AUD-06).
	s.mu.RLock()
	providers := append([]scopeKeyRef(nil), s.scopeProviders...)
	s.mu.RUnlock()
	acc := &scopeAccess{AllowedID: map[scopeKeyRef][]uuid.UUID{}}
	hasAny := false
	for _, sp := range providers {
		fullKind := sp.Kind
		if sp.Module != "" {
			fullKind = sp.Module + "." + sp.Kind
		}
		ss, err := s.Authz.ScopeFilter(ctx, "audit:read", fullKind)
		if err != nil {
			continue
		}
		if ss.All {
			return &scopeAccess{Global: true}, nil
		}
		if len(ss.IDs) > 0 {
			acc.AllowedID[sp] = ss.IDs
			hasAny = true
		}
	}
	if !hasAny {
		return nil, apierr.PermissionDenied("audit:read")
	}
	return acc, nil
}

func mapAuthzErr(err error, perm string) error {
	var pe *module.PermissionError
	if errors.As(err, &pe) {
		return apierr.PermissionDenied(pe.Permission)
	}
	if errors.Is(err, module.ErrPermissionDenied) {
		return apierr.PermissionDenied(perm)
	}
	return err
}

func parseScopeParam(raw string) (*module.ScopeRef, error) {
	modKind, idStr, ok := strings.Cut(raw, ":")
	if !ok {
		return nil, apierr.InvalidRequest("scope must be <module>.<type>:<id>")
	}
	mod, kind, ok := strings.Cut(modKind, ".")
	if !ok || mod == "" || kind == "" {
		return nil, apierr.InvalidRequest("scope must be <module>.<type>:<id>")
	}
	id, err := uuid.Parse(idStr)
	if err != nil {
		return nil, apierr.InvalidRequest("Invalid scope id")
	}
	return &module.ScopeRef{Module: mod, Kind: kind, ID: id}, nil
}

func scanEvent(row pgx.Row) (Event, error) {
	var r store.GetEventRow
	err := row.Scan(
		&r.ID, &r.Seq, &r.OccurredAt, &r.ActorType, &r.ActorID, &r.Action, &r.Module,
		&r.TargetType, &r.TargetID, &r.ScopeModule, &r.ScopeKind, &r.ScopeID,
		&r.Result, &r.Changes, &r.Reason, &r.BatchID, &r.RequestID,
		&r.Ip, &r.UserAgent, &r.ActorName, &r.ActorEmail, &r.AnonymizedAt,
	)
	if err != nil {
		return Event{}, err
	}
	return eventFromRow(r), nil
}

func eventFromRow(r store.GetEventRow) Event {
	ev := Event{
		ID: r.ID, Seq: r.Seq, OccurredAt: r.OccurredAt, ActorType: r.ActorType, ActorID: r.ActorID, Action: r.Action,
		Module: r.Module, TargetType: r.TargetType, TargetID: r.TargetID, ScopeID: r.ScopeID, Result: r.Result,
		Reason: r.Reason, BatchID: r.BatchID, RequestID: r.RequestID, AnonymizedAt: r.AnonymizedAt,
	}
	deref := func(p *string) string {
		if p == nil {
			return ""
		}
		return *p
	}
	ev.ScopeModule, ev.ScopeKind = deref(r.ScopeModule), deref(r.ScopeKind)
	ev.IP, ev.UserAgent, ev.ActorName, ev.ActorEmail = deref(r.Ip), deref(r.UserAgent), deref(r.ActorName), deref(r.ActorEmail)
	ev.Changes = besteffort.Decode[map[string]any](context.Background(), "audit.changes", r.Changes, "audit_event_id", r.ID.String())
	return ev
}

func (m *Module) handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if ob := q.Get("order_by"); ob != "" && ob != "-occurred_at" {
		httpx.Fail(w, r, apierr.InvalidRequest("Only -occurred_at sorting is supported"))
		return
	}
	f, err := parseFilter(q)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	acc, err := m.svc.resolveAuditAccess(r.Context(), f.Scope)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	res, err := m.svc.Query(r.Context(), f, acc)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	m.svc.resolveTargetNames(r.Context(), res.Items)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, res)
}

func (m *Module) handleGet(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "audit_event_id"))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	acc, err := m.svc.resolveAuditAccess(r.Context(), nil)
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	row, err := store.New(m.svc.DB).GetEvent(r.Context(), id)
	if err != nil {
		httpx.Fail(w, r, db.NotFound(err))
		return
	}
	ev := eventFromRow(row)
	if !acc.Global {
		if ev.ScopeID == nil || !containsUUID(acc.AllowedID[scopeKeyRef{Module: ev.ScopeModule, Kind: ev.ScopeKind}], *ev.ScopeID) {
			httpx.Fail(w, r, apierr.NotFound())
			return
		}
	}
	one := []Event{ev}
	m.svc.resolveTargetNames(r.Context(), one)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, one[0])
}

func (m *Module) handleActions(w http.ResponseWriter, r *http.Request) {
	if _, err := m.svc.resolveAuditAccess(r.Context(), nil); err != nil {
		httpx.Fail(w, r, err)
		return
	}
	m.svc.mu.RLock()
	items := append([]ActionCatalogItem(nil), m.svc.actions...)
	m.svc.mu.RUnlock()
	if items == nil {
		items = []ActionCatalogItem{}
	}
	w.Header().Set("Cache-Control", "no-store")
	pagination.WriteSlice(w, r, "audit", items)
}

func handleHistory(s *Service, targetType, idParam, perm string, w http.ResponseWriter, r *http.Request) {
	if _, ok := module.ActorFrom(r.Context()); !ok {
		httpx.Fail(w, r, apierr.Unauthenticated())
		return
	}
	if s.Authz == nil {
		httpx.Fail(w, r, apierr.Internal(errors.New("authz not configured")))
		return
	}
	// History is system-wide data: audit:read (global) sees everything; the object's managing permission (perm,
	// global) sees the changes but not the personal data (M4, PRIV-05).
	canPII := s.Authz.Check(r.Context(), "audit:read", nil) == nil
	if !canPII {
		if perm == "" {
			httpx.Fail(w, r, apierr.PermissionDenied("audit:read"))
			return
		}
		if err := s.Authz.Check(r.Context(), perm, nil); err != nil {
			httpx.Fail(w, r, mapAuthzErr(err, perm))
			return
		}
	}
	tid, err := uuid.Parse(chi.URLParam(r, idParam))
	if err != nil {
		httpx.Fail(w, r, apierr.NotFound()) // malformed id: 404 like an unknown one (DECISIONS O1)
		return
	}
	f, err := parseFilter(r.URL.Query())
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	f.TargetType = targetType
	f.TargetID = &tid
	res, err := s.Query(r.Context(), f, &scopeAccess{Global: true})
	if err != nil {
		httpx.Fail(w, r, err)
		return
	}
	if !canPII {
		for i := range res.Items {
			maskPII(&res.Items[i])
		}
	}
	s.resolveTargetNames(r.Context(), res.Items)
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, res)
}

// maskPII drops the personal data joined from audit_pii; actor_id stays so the event is still traceable.
func maskPII(e *Event) {
	e.IP, e.UserAgent, e.ActorName, e.ActorEmail = "", "", "", ""
}

func parseFilter(q interface{ Get(string) string }) (Filter, error) {
	var f Filter
	if v := q.Get("occurred_after"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return f, apierr.InvalidRequest("occurred_after must be an RFC 3339 timestamp")
		}
		f.OccurredAfter = t
	}
	if v := q.Get("occurred_before"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return f, apierr.InvalidRequest("occurred_before must be an RFC 3339 timestamp")
		}
		f.OccurredBefore = t
	}
	if v := q.Get("occurred_until"); v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return f, apierr.InvalidRequest("occurred_until must be an RFC 3339 timestamp")
		}
		f.OccurredUntil = t
	}
	if v := q.Get("actor_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return f, apierr.InvalidRequest("Invalid actor_id")
		}
		f.ActorID = &id
	}
	if v := q.Get("target_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return f, apierr.InvalidRequest("Invalid target_id")
		}
		f.TargetID = &id
	}
	if v := q.Get("batch_id"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return f, apierr.InvalidRequest("Invalid batch_id")
		}
		f.BatchID = &id
	}
	if v := q.Get("scope"); v != "" {
		sc, err := parseScopeParam(v)
		if err != nil {
			return f, err
		}
		f.Scope = sc
	}
	f.Action = q.Get("action")
	f.Module = q.Get("module")
	f.TargetType = q.Get("target_type")
	f.Result = q.Get("result")
	if f.Result == "failed" { // the name the spec used before; the stored value is failure
		f.Result = ResultFailure
	}
	f.RequestID = q.Get("request_id")
	f.PageToken = q.Get("page_token")
	if v := q.Get("page_size"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			return f, apierr.InvalidRequest("Invalid page_size")
		}
		f.PageSize = n
	}
	f.IncludeTotal = q.Get("include_total") == "true"
	f.IncludeHiddenCount = q.Get("include_hidden_count") == "true"
	return f, nil
}

func containsUUID(list []uuid.UUID, id uuid.UUID) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}

// auditExportKind implements module.ExportKind for "core.audit_events" (spec 8.7).
type auditExportKind struct{ svc *Service }

func (k *auditExportKind) Code() string       { return "core.audit_events" }
func (k *auditExportKind) Permission() string { return "audit:export" } // RBAC-02: export needs audit:export
func (k *auditExportKind) Columns() []module.ColumnDef {
	return []module.ColumnDef{
		{Key: "id", Label: module.I18n{"vi": "ID", "en": "ID"}},
		{Key: "occurred_at", Label: module.I18n{"vi": "Thời điểm", "en": "Occurred at"}},
		{Key: "actor_type", Label: module.I18n{"vi": "Loại tác nhân", "en": "Actor type"}},
		{Key: "actor_id", Label: module.I18n{"vi": "ID tác nhân", "en": "Actor ID"}},
		{Key: "actor_email", Label: module.I18n{"vi": "Email", "en": "Email"}},
		{Key: "action", Label: module.I18n{"vi": "Hành động", "en": "Action"}},
		{Key: "target_type", Label: module.I18n{"vi": "Đối tượng", "en": "Target type"}},
		{Key: "target_id", Label: module.I18n{"vi": "ID đối tượng", "en": "Target ID"}},
		{Key: "result", Label: module.I18n{"vi": "Kết quả", "en": "Result"}},
		{Key: "ip", Label: module.I18n{"vi": "IP", "en": "IP"}},
		{Key: "request_id", Label: module.I18n{"vi": "Request ID", "en": "Request ID"}},
	}
}

type mapGetter map[string]any

func (m mapGetter) Get(k string) string {
	v, ok := m[k]
	if !ok || v == nil {
		return ""
	}
	return fmt.Sprint(v)
}

func (k *auditExportKind) Write(ctx context.Context, params map[string]any, emit func([]string) error) error {
	f, err := parseFilter(mapGetter(params))
	if err != nil {
		return err
	}
	f.PageSize = 200
	acc, err := k.svc.resolveAuditAccess(ctx, f.Scope)
	if err != nil {
		return err
	}
	for {
		res, err := k.svc.Query(ctx, f, acc)
		if err != nil {
			return err
		}
		for _, ev := range res.Items {
			var aid, tid string
			if ev.ActorID != nil {
				aid = ev.ActorID.String()
			}
			if ev.TargetID != nil {
				tid = ev.TargetID.String()
			}
			if err := emit([]string{
				ev.ID.String(),
				ev.OccurredAt.UTC().Format(time.RFC3339),
				ev.ActorType, aid, ev.ActorEmail, ev.Action,
				ev.TargetType, tid, ev.Result, ev.IP, ev.RequestID,
			}); err != nil {
				return err
			}
		}
		if res.NextPageToken == "" {
			break
		}
		f.PageToken = res.NextPageToken
	}
	return nil
}
